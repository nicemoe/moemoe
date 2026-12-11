package moemoe

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"strings"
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

// MessageAuthor 保留消息 author 中的身份、昵称、群角色和机器人标记字段。
type MessageAuthor struct {
	ID             string `json:"id"`
	MemberOpenID   string `json:"member_openid"`
	UserOpenID     string `json:"user_openid"`
	UnionOpenID    string `json:"union_openid"`
	MemberRole     string `json:"member_role"`
	Nickname       string `json:"nickname"`
	MemberNickname string `json:"member_nickname"`
	Bot            bool   `json:"bot"`
}

// MessageMention 保留消息 mentions 中被提及成员的身份与标记字段。
type MessageMention struct {
	ID             string `json:"id"`
	MemberOpenID   string `json:"member_openid"`
	UnionOpenID    string `json:"union_openid"`
	Username       string `json:"username"`
	MemberNickname string `json:"member_nickname"`
	MemberRole     string `json:"member_role"`
	Scope          string `json:"scope"`
	Bot            bool   `json:"bot"`
	IsYou          bool   `json:"is_you"`
}

// MessageAttachment 保留消息 attachments 中的常见媒体字段；完整原文仍在 Payload 中。
type MessageAttachment struct {
	URL         string `json:"url"`
	ContentType string `json:"content_type"`
	Filename    string `json:"filename"`
}

// MessageScene 保留消息 message_scene 中的扩展键值列表（如 msg_idx=、ref_msg_idx=）。
type MessageScene struct {
	Ext []string `json:"ext"`
}

// MessageData 保留消息 d 中的消息 ID、群标识、群名称、正文、发送者、提及列表、附件和引用字段；私聊没有 group_openid。
type MessageData struct {
	ID               string              `json:"id"`
	GroupOpenID      string              `json:"group_openid"`
	UnionGroupOpenID string              `json:"union_group_openid"`
	GroupName        string              `json:"group_name"`
	Content          string              `json:"content"`
	Author           MessageAuthor       `json:"author"`
	Mentions         []MessageMention    `json:"mentions"`
	Attachments      []MessageAttachment `json:"attachments"`
	MessageScene     *MessageScene       `json:"message_scene"`
	MsgElements      []json.RawMessage   `json:"msg_elements"`
}

// MessageEvent 是群 @、普通群或私聊消息，Type 保留 payload.t。
// ID 对应 payload.id，Data.ID 对应 payload.d.id。Payload 保留未知字段及缺失、null 等原始语义。
type MessageEvent struct {
	Bot     BotInfo
	Type    string
	ID      string
	Seq     *uint32
	Data    MessageData
	Payload json.RawMessage

	conn *connection
}

// UserOpenID 按 author.id、member_openid、user_openid 的顺序返回首个非空标识。
func (e *MessageEvent) UserOpenID() string {
	return cmp.Or(e.Data.Author.ID, e.Data.Author.MemberOpenID, e.Data.Author.UserOpenID)
}

// UnionOpenID 返回 author.union_openid；缺失时为空串，不回退到普通 openid。
func (e *MessageEvent) UnionOpenID() string {
	return e.Data.Author.UnionOpenID
}

// UnionGroupOpenID 返回 d.union_group_openid；缺失时为空串，不回退到 group_openid。
func (e *MessageEvent) UnionGroupOpenID() string {
	return e.Data.UnionGroupOpenID
}

// IsGroup 按 group_openid 是否非空判断群聊场景，沿用 Python moemoe 的规则。
func (e *MessageEvent) IsGroup() bool {
	return e.Data.GroupOpenID != ""
}

// Role 返回 author.member_role 原值；缺失时为空，不推断或补写角色。
func (e *MessageEvent) Role() string {
	return e.Data.Author.MemberRole
}

// IsBot 返回发送者是否为机器人（author.bot 为 true）。
func (e *MessageEvent) IsBot() bool {
	return e.Data.Author.Bot
}

func (m MessageMention) isDirectSelf() bool {
	return m.IsYou && m.Scope != "all"
}

func (e *MessageEvent) mentionedSelfID() string {
	for _, m := range e.Data.Mentions {
		if m.isDirectSelf() {
			return cmp.Or(m.MemberOpenID, m.ID)
		}
	}
	return ""
}

// ToMe 对普通群消息检查 mentions 中指向机器人自身的 is_you 标记（排除 scope=="all" 的 @全体成员）或正文中的机器人精确提及；
// 群 @ 和私聊消息返回 true；昵称和 @全体成员 不算提及。
func (e *MessageEvent) ToMe() bool {
	if e.Type != "GROUP_MESSAGE_CREATE" {
		return true
	}
	for _, m := range e.Data.Mentions {
		if m.isDirectSelf() {
			return true
		}
	}
	id := e.Bot.OpenID
	return id != "" && (strings.Contains(e.Data.Content, "<@"+id+">") ||
		strings.Contains(e.Data.Content, "<@!"+id+">"))
}

func stripMentionID(text, id string) string {
	if id == "" || !strings.Contains(text, "<@") {
		return text
	}
	text = strings.ReplaceAll(text, "<@"+id+">", "")
	return strings.ReplaceAll(text, "<@!"+id+">", "")
}

// trimLeadingMention 移除字符串开头的一处 <@id> 或 <@!id> 提及（id 为非空 ASCII 字母数字）。
func trimLeadingMention(s string) string {
	rest, ok := strings.CutPrefix(s, "<@")
	if !ok {
		return s
	}
	rest = strings.TrimPrefix(rest, "!")
	i := 0
	for i < len(rest) {
		c := rest[i]
		if (c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') {
			i++
			continue
		}
		break
	}
	if i == 0 || i >= len(rest) || rest[i] != '>' {
		return s
	}
	return rest[i+1:]
}

// Text 去除正文中的机器人提及和首尾空白，不修改 Data.Content。
// 优先按 Bot.OpenID 与 mentions 中 is_you 对应的标识精确剥离；均未知时，仅群 @ 事件移除开头的一处提及。
func (e *MessageEvent) Text() string {
	text := e.Data.Content
	botID := e.Bot.OpenID
	mentionID := e.mentionedSelfID()
	if botID != "" || mentionID != "" {
		text = stripMentionID(text, botID)
		if mentionID != botID {
			text = stripMentionID(text, mentionID)
		}
	} else if e.Type == "GROUP_AT_MESSAGE_CREATE" {
		text = trimLeadingMention(strings.TrimLeftFunc(text, isCommandSpace))
	}
	return strings.TrimFunc(text, isCommandSpace)
}

// MsgIdx 返回本条消息的引用索引（message_scene.ext 中的 msg_idx=），缺失时为空串。
func (e *MessageEvent) MsgIdx() string {
	return e.sceneExt("msg_idx")
}

// RefMsgIdx 返回本条消息引用的目标索引（message_scene.ext 中的 ref_msg_idx=），缺失时为空串。
func (e *MessageEvent) RefMsgIdx() string {
	return e.sceneExt("ref_msg_idx")
}

// Quoted 返回被引用消息在 msg_elements 中的原始 JSON 对象；未引用或索引未命中时返回 nil。
func (e *MessageEvent) Quoted() json.RawMessage {
	ref := e.RefMsgIdx()
	if ref == "" {
		return nil
	}
	for _, raw := range e.Data.MsgElements {
		var item struct {
			MsgIdx string `json:"msg_idx"`
		}
		if json.Unmarshal(raw, &item) == nil && item.MsgIdx == ref {
			return slices.Clone(raw)
		}
	}
	return nil
}

func (e *MessageEvent) sceneExt(key string) string {
	if e.Data.MessageScene == nil {
		return ""
	}
	prefix := key + "="
	for _, entry := range e.Data.MessageScene.Ext {
		if value, ok := strings.CutPrefix(entry, prefix); ok {
			return value
		}
	}
	return ""
}

func (e *MessageEvent) scene() (kind, target string) {
	if e.IsGroup() {
		return "groups", e.Data.GroupOpenID
	}
	return "users", e.UserOpenID()
}

// Call 经收到本事件的连接发起调用，取消与超时语义同 Server.Call。
func (e *MessageEvent) Call(ctx context.Context, request Call) (Result, error) {
	if e == nil || e.conn == nil {
		return Result{}, ErrDisconnected
	}
	return e.conn.call(ctx, request)
}

type messageHandler struct {
	kind   string
	handle func(context.Context, *MessageEvent) error
}

// OnMessage 注册群 @、普通群和私聊消息回调。回调并发执行，应响应 ctx 的取消并返回。
// 回调返回时，其 ctx 结束，用该 ctx 创建的会话随之关闭。
// 回调返回的错误和 panic 在框架边界记录。调用方在回调外执行 Close，等待回调退出。
func (s *Server) OnMessage(handler func(context.Context, *MessageEvent) error) error {
	return s.onMessage("", handler)
}

// OnGroupAtMessage 只接收 GROUP_AT_MESSAGE_CREATE，回调生命周期同 OnMessage。
func (s *Server) OnGroupAtMessage(handler func(context.Context, *MessageEvent) error) error {
	return s.onMessage("GROUP_AT_MESSAGE_CREATE", handler)
}

// SetAllowBotMessages 设置是否处理发送者 author.bot 为 true 的消息；新服务默认为 true。
// 设为 false 时仍记录收到消息的日志，随后静默跳过会话、命令与消息回调分发。
func (s *Server) SetAllowBotMessages(allow bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.connections == nil {
		return net.ErrClosed
	}
	s.allowBotMessages = allow
	return nil
}

func (s *Server) onMessage(kind string, handler func(context.Context, *MessageEvent) error) error {
	if handler == nil {
		return errors.New("消息回调不能为空")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.connections == nil {
		return net.ErrClosed
	}
	next := make([]messageHandler, len(s.messageHandlers)+1)
	copy(next, s.messageHandlers)
	next[len(s.messageHandlers)] = messageHandler{kind: kind, handle: handler}
	s.messageHandlers = next
	return nil
}

// Event 表示一条通用 QQ 通知事件（如 GROUP_ADD_ROBOT、GROUP_JOIN_REQUEST、GROUP_MEMBER_ADD）。
type Event struct {
	Bot     BotInfo
	Type    string
	ID      string
	Seq     *uint32
	Data    json.RawMessage
	Payload json.RawMessage

	conn          *connection
	fields        eventDataFields
	fieldsDecoded bool
}

type eventHandler struct {
	kind   string
	handle func(context.Context, *Event) error
}

// OnEvent 注册指定事件类型的通知回调（如 "GROUP_ADD_ROBOT"、"GROUP_JOIN_REQUEST"、"GROUP_MEMBER_ADD"）。
// kind 为空字符串时接收全部非消息通知事件。回调不阻塞读取循环，也不消耗消息会话。
func (s *Server) OnEvent(kind string, handler func(context.Context, *Event) error) error {
	if handler == nil {
		return errors.New("事件回调不能为空")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.connections == nil {
		return net.ErrClosed
	}
	next := make([]eventHandler, len(s.eventHandlers)+1)
	copy(next, s.eventHandlers)
	next[len(s.eventHandlers)] = eventHandler{kind: kind, handle: handler}
	s.eventHandlers = next
	return nil
}

type eventDataFields struct {
	GroupOpenID      string `json:"group_openid"`
	UnionGroupOpenID string `json:"union_group_openid"`
	MemberOpenID     string `json:"member_openid"`
	UnionOpenID      string `json:"union_openid"`
	JoinRequestID    string `json:"join_request_id"`
}

func decodeEventFields(raw json.RawMessage) eventDataFields {
	var fields eventDataFields
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &fields)
	}
	return fields
}

func (e *Event) parsedFields() eventDataFields {
	if e == nil {
		return eventDataFields{}
	}
	if e.fieldsDecoded {
		return e.fields
	}
	return decodeEventFields(e.Data)
}

// GroupOpenID 返回事件载荷 d.group_openid；不存在时返回空串。
func (e *Event) GroupOpenID() string { return e.parsedFields().GroupOpenID }

// UnionGroupOpenID 返回事件载荷 d.union_group_openid；不存在时返回空串。
func (e *Event) UnionGroupOpenID() string { return e.parsedFields().UnionGroupOpenID }

// MemberOpenID 返回事件载荷 d.member_openid；不存在时返回空串。
func (e *Event) MemberOpenID() string { return e.parsedFields().MemberOpenID }

// UnionOpenID 返回事件载荷 d.union_openid；不存在时返回空串。
func (e *Event) UnionOpenID() string { return e.parsedFields().UnionOpenID }

// JoinRequestID 返回事件载荷 d.join_request_id；不存在时返回空串。
func (e *Event) JoinRequestID() string { return e.parsedFields().JoinRequestID }

// Call 使用收到本通知的机器人连接发送 robot 接口请求。
func (e *Event) Call(ctx context.Context, request Call) (Result, error) {
	if e == nil || e.conn == nil {
		return Result{}, ErrDisconnected
	}
	return e.conn.call(ctx, request)
}

// Send 向本通知所属群回复组合消息，携带 event_id（省略 msg_id）与 passive:"auto"。
func (e *Event) Send(ctx context.Context, message Message) ([]Result, error) {
	if e == nil || e.conn == nil {
		return nil, ErrDisconnected
	}
	groupID := e.GroupOpenID()
	if groupID == "" {
		return nil, errors.New("通知事件缺少 group_openid，无法回复群消息")
	}
	return sendToConn(ctx, e.conn, "groups", groupID, "", e.ID, "Event "+e.Type+" completed", message)
}

// StartTask 启动归属于收到本通知的机器人连接的后台任务。
func (e *Event) StartTask(fn func(context.Context) error) (*Task, error) {
	if fn == nil {
		return nil, errors.New("后台任务函数不能为空")
	}
	if e == nil || e.conn == nil {
		return nil, ErrDisconnected
	}
	return e.conn.startTask(fn)
}

func (e *Event) clone() *Event {
	copied := *e
	copied.Bot.Ready = slices.Clone(e.Bot.Ready)
	copied.Data = slices.Clone(e.Data)
	copied.Payload = slices.Clone(e.Payload)
	if e.Seq != nil {
		seq := *e.Seq
		copied.Seq = &seq
	}
	return &copied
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
	info := BotInfo{
		ID: c.id, AppID: data.AppID, OpenID: data.OpenID, Name: data.Name, Ready: raw,
	}
	c.mu.Lock()
	c.info = info
	c.mu.Unlock()
	openid := cmp.Or(info.OpenID, "(unknown)")
	slog.Info(fmt.Sprintf("[Bot %s] Ready %s[%s]", c.id, info.Name, openid))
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
	c.mu.Lock()
	c.info.AppID = appID
	botInfo := c.info
	c.mu.Unlock()
	switch payload.Type {
	case "GROUP_AT_MESSAGE_CREATE", "GROUP_MESSAGE_CREATE", "C2C_MESSAGE_CREATE":
	default:
		c.server.mu.RLock()
		registered := c.server.eventHandlers
		c.server.mu.RUnlock()
		matched := 0
		for _, h := range registered {
			if h.kind == "" || h.kind == payload.Type {
				matched++
			}
		}
		if matched == 0 || c.closedErr() != nil {
			return nil
		}
		c.dispatchEvent(&Event{
			Bot:           botInfo,
			Type:          payload.Type,
			ID:            payload.ID,
			Seq:           payload.Seq,
			Data:          payload.Data,
			Payload:       raw,
			conn:          c,
			fields:        decodeEventFields(payload.Data),
			fieldsDecoded: true,
		}, registered, matched)
		return nil
	}

	var data *MessageData
	if err := json.Unmarshal(payload.Data, &data); err != nil {
		return fmt.Errorf("解码 %s.d: %w", payload.Type, err)
	}
	if data == nil {
		return fmt.Errorf("%s 缺少有效的 d", payload.Type)
	}
	if data.ID == "" {
		return fmt.Errorf("%s 缺少有效的 id", payload.Type)
	}
	if payload.Type != "C2C_MESSAGE_CREATE" && data.GroupOpenID == "" {
		return fmt.Errorf("%s 缺少有效的 group_openid", payload.Type)
	}

	event := &MessageEvent{
		Bot: botInfo, Type: payload.Type, ID: payload.ID, Seq: payload.Seq, Data: *data,
		Payload: raw, conn: c,
	}
	if event.UserOpenID() == "" {
		return fmt.Errorf("%s 缺少发送者 id、member_openid 或 user_openid", payload.Type)
	}
	logInfo(func() string { return formatMessageLog(event) })
	if event.Data.Author.Bot {
		c.server.mu.RLock()
		allowBot := c.server.allowBotMessages
		c.server.mu.RUnlock()
		if !allowBot {
			return nil
		}
	}
	if c.deliverSession(event) {
		return nil
	}

	c.server.mu.RLock()
	registered := c.server.messageHandlers
	c.server.mu.RUnlock()
	matched := 0
	for _, h := range registered {
		if h.kind == "" || h.kind == event.Type {
			matched++
		}
	}
	if matched == 0 || c.closedErr() != nil {
		return nil
	}
	c.tasks.Add(matched)

	dispatched := 0
	for _, h := range registered {
		if h.kind != "" && h.kind != event.Type {
			continue
		}
		dispatched++
		item := event
		if dispatched < matched {
			item = event.clone()
		} else {
			item.Bot.Ready = slices.Clone(item.Bot.Ready)
		}
		go c.handle(h.handle, item)
	}
	return nil
}

func (e *MessageEvent) clone() *MessageEvent {
	copy := *e
	copy.Payload = slices.Clone(e.Payload)
	copy.Bot.Ready = slices.Clone(e.Bot.Ready)
	copy.Data.Mentions = slices.Clone(e.Data.Mentions)
	copy.Data.Attachments = slices.Clone(e.Data.Attachments)
	if e.Data.MessageScene != nil {
		scene := MessageScene{Ext: slices.Clone(e.Data.MessageScene.Ext)}
		copy.Data.MessageScene = &scene
	}
	if len(e.Data.MsgElements) > 0 {
		elems := make([]json.RawMessage, len(e.Data.MsgElements))
		for i, raw := range e.Data.MsgElements {
			elems[i] = slices.Clone(raw)
		}
		copy.Data.MsgElements = elems
	}
	if e.Seq != nil {
		seq := *e.Seq
		copy.Seq = &seq
	}
	return &copy
}

func (c *connection) handle(handler func(context.Context, *MessageEvent) error, event *MessageEvent) {
	defer c.tasks.Done()
	ctx, cancel := context.WithCancel(c.ctx)
	defer cancel() // 回调结束时释放用该 context 创建的会话。
	runProtected(ctx, fmt.Sprintf("[Bot %s] Message %s handler", c.id, eventLogID(event)), func(ctx context.Context) error {
		return handler(ctx, event)
	})
}

func (c *connection) dispatchEvent(event *Event, registered []eventHandler, matched int) {
	c.tasks.Add(matched)
	dispatched := 0
	for _, h := range registered {
		if h.kind != "" && h.kind != event.Type {
			continue
		}
		dispatched++
		item := event
		if dispatched < matched {
			item = event.clone()
		} else {
			item.Bot.Ready = slices.Clone(item.Bot.Ready)
		}
		go c.handleEvent(h.handle, item)
	}
}

func (c *connection) handleEvent(handler func(context.Context, *Event) error, event *Event) {
	defer c.tasks.Done()
	ctx, cancel := context.WithCancel(c.ctx)
	defer cancel()
	runProtected(ctx, fmt.Sprintf("[Bot %s] Event %s (%s) handler", c.id, event.Type, messageLogID(event.ID)), func(ctx context.Context) error {
		return handler(ctx, event)
	})
}
