package moemoe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"runtime/debug"
	"slices"
)

// BotInfo 是收到事件时的机器人身份快照，ID 来自连接头 X-Bot-Id。
type BotInfo struct {
	ID     string
	AppID  string
	OpenID string
	Name   string
	// Ready 保留最近一帧 ready.data 原文，尚未收到 ready 时为 nil。
	Ready json.RawMessage
}

// GroupMessageAuthor 保留群消息 author 中的身份和昵称字段。
type GroupMessageAuthor struct {
	ID             string `json:"id"`
	MemberOpenID   string `json:"member_openid"`
	Nickname       string `json:"nickname"`
	MemberNickname string `json:"member_nickname"`
}

// GroupMessage 保留群消息 d 中的消息 ID、群标识、正文和发送者。
type GroupMessage struct {
	ID          string             `json:"id"`
	GroupOpenID string             `json:"group_openid"`
	Content     string             `json:"content"`
	Author      GroupMessageAuthor `json:"author"`
}

// GroupAtMessage 是 GROUP_AT_MESSAGE_CREATE 事件。
// ID 对应 payload.id，Data.ID 对应 payload.d.id。Payload 保留未知字段及缺失、null 等原始语义。
type GroupAtMessage struct {
	Bot     BotInfo
	ID      string
	Seq     *uint32
	Data    GroupMessage
	Payload json.RawMessage

	conn *connection
}

// UserOpenID 返回发言人标识，沿用 Python moemoe 的 author.id 优先、member_openid 次之的规则。
func (e *GroupAtMessage) UserOpenID() string {
	if e.Data.Author.ID != "" {
		return e.Data.Author.ID
	}
	return e.Data.Author.MemberOpenID
}

// Call 经收到本事件的连接发起调用，取消与超时语义同 Server.Call。
func (e *GroupAtMessage) Call(ctx context.Context, request Call) (Result, error) {
	if e.conn == nil {
		return Result{}, ErrDisconnected
	}
	return e.conn.call(ctx, request)
}

// OnGroupAtMessage 注册群 @ 消息回调。回调并发执行，应响应 ctx 的取消并返回。
// 回调返回时，其 ctx 结束，用该 ctx 创建的会话随之关闭。
// 回调返回的错误和 panic 在框架边界记录。调用方在回调外执行 Close，等待回调退出。
func (s *Server) OnGroupAtMessage(handler func(context.Context, *GroupAtMessage) error) error {
	if handler == nil {
		return errors.New("群 @ 消息回调不能为空")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.connections == nil {
		return net.ErrClosed
	}
	s.groupAtHandlers = append(s.groupAtHandlers, handler)
	return nil
}

func (c *connection) ready(raw json.RawMessage) error {
	var data struct {
		AppID  string `json:"app_id"`
		OpenID string `json:"openid"`
		Name   string `json:"name"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return fmt.Errorf("解码 ready.data: %w", err)
	}
	if data.AppID == "" {
		return errors.New("ready.data 缺少有效的 app_id")
	}
	c.info = BotInfo{
		ID: c.id, AppID: data.AppID, OpenID: data.OpenID, Name: data.Name, Ready: raw,
	}
	return nil
}

func (c *connection) event(appID string, raw json.RawMessage) error {
	if appID == "" {
		return errors.New("event 帧缺少有效的 app_id")
	}
	var payload struct {
		ID   string          `json:"id"`
		Seq  *uint32         `json:"s"`
		Type string          `json:"t"`
		Data json.RawMessage `json:"d"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return fmt.Errorf("解码 event.payload: %w", err)
	}
	if payload.Type == "" {
		return errors.New("event.payload 缺少有效的 t")
	}
	c.info.AppID = appID
	if payload.Type != "GROUP_AT_MESSAGE_CREATE" {
		return nil
	}

	var data *GroupMessage
	if err := json.Unmarshal(payload.Data, &data); err != nil {
		return fmt.Errorf("解码 GROUP_AT_MESSAGE_CREATE.d: %w", err)
	}
	if data == nil {
		return errors.New("GROUP_AT_MESSAGE_CREATE 缺少有效的 d")
	}
	if data.ID == "" || data.GroupOpenID == "" {
		return errors.New("GROUP_AT_MESSAGE_CREATE 缺少有效的 id 或 group_openid")
	}
	if data.Author.ID == "" && data.Author.MemberOpenID == "" {
		return errors.New("GROUP_AT_MESSAGE_CREATE 缺少发送者 id 或 member_openid")
	}

	event := &GroupAtMessage{
		Bot: c.info, ID: payload.ID, Seq: payload.Seq, Data: *data,
		Payload: raw, conn: c,
	}
	if consumed, err := c.deliverSession(event); err != nil || consumed {
		return err
	}

	c.server.mu.Lock()
	handlers := slices.Clone(c.server.groupAtHandlers)
	c.server.mu.Unlock()
	c.mu.Lock()
	if c.endErr != nil {
		c.mu.Unlock()
		return nil
	}
	c.tasks.Add(len(handlers))
	c.mu.Unlock()

	for _, handler := range handlers {
		go c.handle(handler, event.clone())
	}
	return nil
}

func (e *GroupAtMessage) clone() *GroupAtMessage {
	copy := *e
	copy.Payload = slices.Clone(e.Payload)
	copy.Bot.Ready = slices.Clone(e.Bot.Ready)
	if e.Seq != nil {
		seq := *e.Seq
		copy.Seq = &seq
	}
	return &copy
}

func (c *connection) handle(handler func(context.Context, *GroupAtMessage) error, event *GroupAtMessage) {
	defer c.tasks.Done()
	ctx, cancel := context.WithCancel(c.ctx)
	defer cancel() // 回调结束时释放用该 context 创建的会话。
	defer func() {
		if value := recover(); value != nil {
			slog.Error("群 @ 消息回调 panic", "bot_id", c.id, "message_id", event.Data.ID,
				"panic", value, "stack", string(debug.Stack()))
		}
	}()
	if c.ctx.Err() != nil {
		return
	}
	if err := handler(ctx, event); err != nil {
		if c.ctx.Err() != nil && (errors.Is(err, context.Canceled) || errors.Is(err, ErrDisconnected)) {
			return
		}
		slog.Error("群 @ 消息回调失败", "bot_id", c.id, "message_id", event.Data.ID, "error", err)
	}
}
