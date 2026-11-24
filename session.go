package moemoe

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"slices"
	"time"
)

// ErrSessionClosed 表示会话已关闭，且已接收的消息已读完。
var ErrSessionClosed = errors.New("会话已关闭")

// ErrTooManySessions 表示服务同时打开的会话数已达到 Python moemoe 默认的 1000 个上限。
var ErrTooManySessions = errors.New("会话数已达到 1000 个上限")

const maxSessions = 1000

type sessionKey struct {
	scope   string
	groupID string
	userID  string
}

// Session 接收原机器人连接、指定群及用户范围内的后续群 @ 消息。
// 使用 Capture 创建；调用方应 defer Close，并向 Wait 传递当前操作的 context。
type Session struct {
	conn    *connection
	key     sessionKey
	owner   context.Context
	timeout time.Duration
	match   func(*GroupAtMessage) bool

	// 以下状态及所属连接的会话表由 conn.mu 保护。
	queue     []*GroupAtMessage
	changed   chan struct{}
	closed    bool
	stopOwner func() bool
}

// Capture 打开会话。scope 为 user 时只收本群同一用户，scene 时接收本群任意用户。
// timeout 显式指定每次 Wait 的时长，零或负数只允许读取已有消息；常用值为 time.Minute。
// match 为 nil 时全收，否则在读取循环中同步判断，必须快速返回且不能调用接口或等待。
// ctx 结束时关闭会话；回调中应传入回调的 ctx，使会话随回调结束而关闭。
func (e *GroupAtMessage) Capture(ctx context.Context, scope string, timeout time.Duration, match func(*GroupAtMessage) bool) (*Session, error) {
	if scope != "user" && scope != "scene" {
		return nil, fmt.Errorf("会话 scope 必须为 user 或 scene，实际为 %q", scope)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c := e.conn
	if c == nil {
		return nil, ErrDisconnected
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.endErr != nil {
		return nil, c.endErr
	}
	if c.server.sessionCount.Add(1) > maxSessions {
		c.server.sessionCount.Add(-1)
		return nil, ErrTooManySessions
	}
	session := &Session{
		conn: c, key: groupSessionKey(e, scope), owner: ctx, timeout: timeout,
		match: match, changed: make(chan struct{}),
	}
	if c.sessions == nil {
		c.sessions = make(map[sessionKey][]*Session)
	}
	c.sessions[session.key] = append(c.sessions[session.key], session)
	session.stopOwner = context.AfterFunc(ctx, session.Close)
	return session, nil
}

// PromptText 先打开会话，再发送文本问题并等待一条回复，结束时关闭会话。
// scope、timeout 和 match 含义同 Capture；timeout 从文本发送成功后的 Wait 开始计算。
// 提问失败直接返回发送错误，发送回执到达前收到的匹配消息会排队保留。
func (e *GroupAtMessage) PromptText(ctx context.Context, text, scope string, timeout time.Duration, match func(*GroupAtMessage) bool) (*GroupAtMessage, error) {
	session, err := e.Capture(ctx, scope, timeout, match)
	if err != nil {
		return nil, err
	}
	defer session.Close()
	if _, err := e.SendText(ctx, text); err != nil {
		return nil, err
	}
	return session.Wait(ctx)
}

// Wait 按到达顺序取下一条消息，每次调用重新计算 timeout。
// 超时返回 context.DeadlineExceeded，取消返回 context 错误，并关闭会话。
// ctx 和原连接仍有效时，主动 Close 后可读完已接收的消息；断线返回 ErrDisconnected 原因。
func (s *Session) Wait(ctx context.Context) (*GroupAtMessage, error) {
	waitCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	for {
		s.conn.mu.Lock()
		var err error
		switch {
		case s.conn.endErr != nil:
			err = s.conn.endErr
		case s.conn.ctx.Err() != nil:
			err = fmt.Errorf("%w: %w", ErrDisconnected, context.Cause(s.conn.ctx))
		case ctx.Err() != nil:
			err = ctx.Err()
		case s.owner.Err() != nil:
			err = s.owner.Err()
		}
		if err != nil {
			s.closeLocked()
			s.conn.mu.Unlock()
			return nil, err
		}
		if len(s.queue) != 0 {
			event := s.queue[0]
			s.queue[0] = nil
			s.queue = s.queue[1:]
			if len(s.queue) == 0 {
				s.queue = nil
			}
			s.conn.mu.Unlock()
			return event, nil
		}
		if s.closed {
			s.conn.mu.Unlock()
			return nil, ErrSessionClosed
		}
		if err := waitCtx.Err(); err != nil {
			s.closeLocked()
			s.conn.mu.Unlock()
			return nil, err
		}
		changed := s.changed
		s.conn.mu.Unlock()
		select {
		case <-changed:
		case <-s.owner.Done():
		case <-s.conn.ctx.Done():
		case <-waitCtx.Done():
		}
	}
}

// Close 注销会话并唤醒等待者，可重复调用；已接收的消息仍可由 Wait 读完。
func (s *Session) Close() {
	s.conn.mu.Lock()
	defer s.conn.mu.Unlock()
	s.closeLocked()
}

func (s *Session) closeLocked() {
	if s.closed {
		return
	}
	s.closed = true
	s.stopOwner()
	sessions := s.conn.sessions[s.key]
	if index := slices.Index(sessions, s); index >= 0 {
		sessions = slices.Delete(sessions, index, index+1)
	}
	if len(sessions) == 0 {
		delete(s.conn.sessions, s.key)
	} else {
		s.conn.sessions[s.key] = sessions
	}
	s.conn.server.sessionCount.Add(-1)
	close(s.changed)
}

// 会话键、优先顺序及排队语义依据 Python moemoe 0.0.8 的 session.py，许可证见 LICENSE.moemoe。
func groupSessionKey(event *GroupAtMessage, scope string) sessionKey {
	key := sessionKey{scope: scope, groupID: event.Data.GroupOpenID}
	if scope == "user" {
		key.userID = event.UserOpenID()
	}
	return key
}

func (c *connection) deliverSession(event *GroupAtMessage) (bool, error) {
	for _, scope := range []string{"user", "scene"} {
		c.mu.Lock()
		sessions := slices.Clone(c.sessions[groupSessionKey(event, scope)])
		c.mu.Unlock()
		for _, session := range sessions {
			c.mu.Lock()
			closed := session.closed || session.owner.Err() != nil || c.endErr != nil
			c.mu.Unlock()
			if closed {
				continue
			}
			candidate := event.clone()
			matched, err := session.matches(candidate)
			if err != nil {
				return false, err
			}
			if !matched {
				continue
			}
			c.mu.Lock()
			if !session.closed && session.owner.Err() == nil && c.endErr == nil {
				session.queue = append(session.queue, candidate)
				close(session.changed)
				session.changed = make(chan struct{})
				c.mu.Unlock()
				return true, nil
			}
			c.mu.Unlock()
		}
	}
	return false, nil
}

func (s *Session) matches(event *GroupAtMessage) (matched bool, err error) {
	defer func() {
		if value := recover(); value != nil {
			err = fmt.Errorf("会话匹配回调 panic: %v\n%s", value, debug.Stack())
		}
	}()
	return s.match == nil || s.match(event), nil
}
