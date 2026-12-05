package moemoe

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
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
	scope  string
	kind   string
	target string
	userID string
}

// Session 接收原机器人连接、指定群聊或私聊及用户范围内的后续消息。
// 使用 Capture 创建；调用方应 defer Close，并向 Wait 传递当前操作的 context。
type Session struct {
	conn    *connection
	key     sessionKey
	owner   context.Context
	timeout time.Duration
	match   func(*MessageEvent) bool

	// 以下状态及所属连接的会话表由 conn.mu 保护。
	queue     []*MessageEvent
	changed   chan struct{}
	closed    bool
	stopOwner func() bool
}

// Capture 打开会话。scope 为 user 时只收同一场景内的同一用户，scene 时接收该场景任意用户。
// 场景以群 openid 或私聊对方 openid 区分；群 @ 和普通群消息属于同一群聊场景。
// timeout 显式指定每次 Wait 的时长，零或负数只允许读取已有消息；常用值为 time.Minute。
// match 为 nil 时全收，否则在读取循环中同步判断，必须快速返回且不能调用接口或等待。
// ctx 结束时关闭会话；回调中应传入回调的 ctx，使会话随回调结束而关闭。
func (e *MessageEvent) Capture(ctx context.Context, scope string, timeout time.Duration, match func(*MessageEvent) bool) (*Session, error) {
	if scope != "user" && scope != "scene" {
		return nil, fmt.Errorf("会话 scope 必须为 user 或 scene，实际为 %q", scope)
	}
	if e == nil || e.conn == nil {
		return nil, ErrDisconnected
	}
	c := e.conn
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.endErr != nil {
		return nil, c.endErr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if c.server.sessionCount.Add(1) > maxSessions {
		c.server.sessionCount.Add(-1)
		return nil, ErrTooManySessions
	}
	session := &Session{
		conn: c, key: messageSessionKey(e, scope), owner: ctx, timeout: timeout,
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
func (e *MessageEvent) PromptText(ctx context.Context, text, scope string, timeout time.Duration, match func(*MessageEvent) bool) (*MessageEvent, error) {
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
func (s *Session) Wait(ctx context.Context) (*MessageEvent, error) {
	waitCtx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	for {
		s.conn.mu.Lock()
		var err error
		switch {
		case s.conn.endErr != nil:
			err = s.conn.endErr
		case s.conn.ctx.Err() != nil:
			err = wrapDisconnect(context.Cause(s.conn.ctx))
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
func messageSessionKey(event *MessageEvent, scope string) sessionKey {
	kind, target := event.scene()
	key := sessionKey{scope: scope, kind: kind, target: target}
	if scope == "user" {
		key.userID = event.UserOpenID()
	}
	return key
}

func (s *Session) deliverLocked(event *MessageEvent) {
	s.queue = append(s.queue, event)
	close(s.changed)
	s.changed = make(chan struct{})
}

func (c *connection) deliverSession(event *MessageEvent) bool {
	if c.server.sessionCount.Load() == 0 {
		return false
	}
	c.mu.Lock()
	if len(c.sessions) == 0 {
		c.mu.Unlock()
		return false
	}
	kind, target := event.scene()
	userSessions := slices.Clone(c.sessions[sessionKey{scope: "user", kind: kind, target: target, userID: event.UserOpenID()}])
	var sceneSessions []*Session
	if len(userSessions) == 0 {
		sceneSessions = slices.Clone(c.sessions[sessionKey{scope: "scene", kind: kind, target: target}])
	}
	c.mu.Unlock()

	if len(userSessions) > 0 {
		for _, session := range userSessions {
			if session.tryDeliver(event) {
				return true
			}
		}
		c.mu.Lock()
		sceneSessions = slices.Clone(c.sessions[sessionKey{scope: "scene", kind: kind, target: target}])
		c.mu.Unlock()
	}

	for _, session := range sceneSessions {
		if session.tryDeliver(event) {
			return true
		}
	}
	return false
}

func (s *Session) tryDeliver(event *MessageEvent) bool {
	c := s.conn
	if s.match == nil {
		c.mu.Lock()
		defer c.mu.Unlock()
		if s.closed || s.owner.Err() != nil {
			return false
		}
		event.Bot.Ready = slices.Clone(event.Bot.Ready)
		s.deliverLocked(event)
		return true
	}
	c.mu.Lock()
	active := !s.closed && s.owner.Err() == nil
	c.mu.Unlock()
	if !active {
		return false
	}
	candidate := event.clone()
	matched, panicked := s.matches(candidate)
	c.mu.Lock()
	defer c.mu.Unlock()
	if panicked {
		s.closeLocked()
		return true
	}
	if !matched || s.closed || s.owner.Err() != nil {
		return false
	}
	s.deliverLocked(candidate)
	return true
}

func (s *Session) matches(event *MessageEvent) (matched, panicked bool) {
	defer func() {
		if value := recover(); value != nil {
			slog.Error(fmt.Sprintf("[Bot %s] Session match %s panicked: %v\n%s",
				s.conn.id, eventLogID(event), value, debug.Stack()))
			panicked = true
		}
	}()
	return s.match(event), false
}
