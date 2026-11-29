package moemoe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
)

// Segment 是组合消息中的一个消息段（Text、At、Image、Markdown）。
type Segment interface {
	segment()
}

// Text 是一段纯文本消息。
type Text string

func (Text) segment() {}

// At 提及指定成员（openid）或群内全体成员（"all"）。
// 私聊场景不支持 At("all")。
type At string

func (At) segment() {}

// Image 表示一张通过公网 URL 发送的图片。发送前先交给 QQ 转存取得 file_info。
type Image string

func (Image) segment() {}

// Markdown 是 Markdown 消息的正文与平台图片校验设置，既可单独发送也可作为组合消息段使用。
type Markdown struct {
	Content string `json:"content"`
	// ForceVerifyImageResource 为 true 时要求 QQ 在图片转存失败时拒绝整条消息。
	// false 时省略该字段，沿用平台默认行为。
	ForceVerifyImageResource bool `json:"force_verify_image_resource,omitempty"`
}

func (Markdown) segment() {}

// Message 是按顺序排列的一组消息段。
type Message []Segment

// Text 返回消息中所有 Text 段按顺序拼接的结果，忽略非文本段。
func (m Message) Text() string {
	var b strings.Builder
	for _, seg := range m {
		if text, ok := seg.(Text); ok {
			b.WriteString(string(text))
		}
	}
	return b.String()
}

type textMessageBody struct {
	Content string `json:"content"`
	MsgType int    `json:"msg_type"`
	MsgID   string `json:"msg_id,omitempty"`
	EventID string `json:"event_id,omitempty"`
}

type markdownMessageBody struct {
	MsgType  int      `json:"msg_type"`
	Markdown Markdown `json:"markdown"`
	MsgID    string   `json:"msg_id,omitempty"`
	EventID  string   `json:"event_id,omitempty"`
}

type mediaInfo struct {
	FileInfo string `json:"file_info"`
}

type mediaMessageBody struct {
	Content string    `json:"content,omitempty"`
	MsgType int       `json:"msg_type"`
	Media   mediaInfo `json:"media"`
	MsgID   string    `json:"msg_id,omitempty"`
	EventID string    `json:"event_id,omitempty"`
}

// Send 按 Python moemoe 的 Message.build 规则组合并依次发送消息，返回每条已发送消息的回执。
// 所有消息段校验通过后才转存图片；全部图片转存完成后再依次发送消息体。
// 任一校验、转存或发送失败时立即停止，返回已完成发送的回执切片和错误。
func (e *MessageEvent) Send(ctx context.Context, message Message) ([]Result, error) {
	if e == nil || e.conn == nil {
		return nil, ErrDisconnected
	}
	kind, target := e.scene()
	return sendToConn(ctx, e.conn, kind, target, e.Data.ID, "", "Message "+eventLogID(e)+" reply", message)
}

// SendGroup 向指定机器人所在群主动发送组合消息，省略 msg_id 并携带 passive:"auto"。
// 机器人不在线时返回 ErrDisconnected；消息分段、图片转存与部分失败语义同 MessageEvent.Send。
func (s *Server) SendGroup(ctx context.Context, botID, groupOpenID string, message Message) ([]Result, error) {
	if groupOpenID == "" {
		return nil, errors.New("群 openid 不能为空")
	}
	s.mu.RLock()
	conn := s.connections[botID]
	s.mu.RUnlock()
	if conn == nil {
		return nil, fmt.Errorf("机器人 %q 发送群消息 %s: %w", botID, groupOpenID, ErrDisconnected)
	}
	return sendToConn(ctx, conn, "groups", groupOpenID, "", "", "Group "+groupOpenID+" message", message)
}

func sendToConn(ctx context.Context, conn *connection, kind, target, msgID, eventID, logLabel string, message Message) ([]Result, error) {
	var texts strings.Builder
	var images []string
	var hasMarkdown, everyone, verifyImage bool

	for _, seg := range message {
		switch item := seg.(type) {
		case nil:
			return nil, errors.New("消息段不能为空")
		case Text:
			texts.WriteString(string(item))
		case At:
			if item == "all" {
				if kind != "groups" {
					return nil, errors.New("私聊不支持 @ 全体成员")
				}
				everyone = true
				texts.WriteString("<qqbot-at-everyone />")
			} else {
				texts.WriteString(`<qqbot-at-user id="`)
				texts.WriteString(string(item))
				texts.WriteString(`" />`)
			}
		case Image:
			images = append(images, string(item))
		case Markdown:
			texts.WriteString(item.Content)
			hasMarkdown = true
			verifyImage = verifyImage || item.ForceVerifyImageResource
		default:
			return nil, fmt.Errorf("不支持的消息段类型: %T", seg)
		}
	}

	content := texts.String()
	bodies := make([]any, 0, len(images)+1)
	if hasMarkdown {
		bodies = append(bodies, markdownMessageBody{
			MsgType: 2,
			Markdown: Markdown{
				Content:                  content,
				ForceVerifyImageResource: verifyImage,
			},
			MsgID:   msgID,
			EventID: eventID,
		})
		content = ""
	}
	for index, url := range images {
		media, _, err := uploadImageToConn(ctx, conn, kind, target, url)
		if err != nil {
			return nil, err
		}
		body := mediaMessageBody{
			MsgType: 7,
			Media:   media,
			MsgID:   msgID,
			EventID: eventID,
		}
		if index == 0 && content != "" && !everyone {
			body.Content = content
			content = ""
		}
		bodies = append(bodies, body)
	}
	if content != "" || len(bodies) == 0 {
		bodies = slices.Insert(bodies, 0, any(textMessageBody{
			Content: content,
			MsgType: 0,
			MsgID:   msgID,
			EventID: eventID,
		}))
	}

	results := make([]Result, 0, len(bodies))
	for _, body := range bodies {
		res, err := sendPayload(ctx, conn, kind, target, logLabel, body)
		if err != nil {
			return results, err
		}
		results = append(results, res)
	}
	return results, nil
}

func sendPayload(ctx context.Context, conn *connection, kind, target, logLabel string, payload any) (Result, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return Result{}, fmt.Errorf("编码消息: %w", err)
	}
	result, err := conn.call(ctx, Call{
		Method:  http.MethodPost,
		Path:    "/v2/" + kind + "/" + target + "/messages",
		Body:    body,
		Passive: "auto",
	})
	if err == nil {
		slog.Info(fmt.Sprintf("[Bot %s] %s sent", conn.id, logLabel))
	}
	return result, err
}

func uploadImageToConn(ctx context.Context, conn *connection, kind, target, url string) (mediaInfo, Result, error) {
	body, err := json.Marshal(struct {
		FileType   int    `json:"file_type"`
		URL        string `json:"url"`
		SrvSendMsg bool   `json:"srv_send_msg"`
	}{
		FileType:   1,
		URL:        url,
		SrvSendMsg: false,
	})
	if err != nil {
		return mediaInfo{}, Result{}, fmt.Errorf("编码图片转存请求: %w", err)
	}
	path := "/v2/" + kind + "/" + target + "/files"
	upload, err := conn.call(ctx, Call{Method: http.MethodPost, Path: path, Body: body})
	if err != nil {
		return mediaInfo{}, upload, err
	}

	var media mediaInfo
	if err := json.Unmarshal(upload.Body, &media); err != nil {
		return mediaInfo{}, upload, fmt.Errorf("解码 %s 图片转存回执（status=%d trace=%q）: %w", path, upload.Status, upload.Trace, err)
	}
	if media.FileInfo == "" {
		return mediaInfo{}, upload, fmt.Errorf("%s 图片转存回执缺少有效的 file_info（status=%d trace=%q）", path, upload.Status, upload.Trace)
	}
	return media, upload, nil
}

func (e *MessageEvent) sendMessage(ctx context.Context, payload any) (Result, error) {
	if e == nil || e.conn == nil {
		return Result{}, ErrDisconnected
	}
	kind, target := e.scene()
	return sendPayload(ctx, e.conn, kind, target, "Message "+eventLogID(e)+" reply", payload)
}

func (e *MessageEvent) uploadImage(ctx context.Context, url string) (mediaInfo, Result, error) {
	if e == nil || e.conn == nil {
		return mediaInfo{}, Result{}, ErrDisconnected
	}
	kind, target := e.scene()
	return uploadImageToConn(ctx, e.conn, kind, target, url)
}

// SendText 向本事件所在群或私聊对方发送文本，携带 Data.ID 作为 msg_id。
// robot 根据 passive:"auto" 处理被动凭据和回复序号，实际使用情况保留在 Result.Passive。
// 发送使用收到事件的连接及传入的 ctx，返回对应回执或调用错误。
func (e *MessageEvent) SendText(ctx context.Context, text string) (Result, error) {
	if e == nil || e.conn == nil {
		return Result{}, ErrDisconnected
	}
	return e.sendMessage(ctx, textMessageBody{
		Content: text,
		MsgType: 0,
		MsgID:   e.Data.ID,
	})
}

// SendMarkdown 向本事件所在群或私聊对方发送一条 Markdown 消息，正文原样传给 QQ。
// 使用事件原连接及传入的 ctx，msg_id 和 passive 规则同 SendText，返回对应回执或调用错误。
func (e *MessageEvent) SendMarkdown(ctx context.Context, markdown Markdown) (Result, error) {
	if e == nil || e.conn == nil {
		return Result{}, ErrDisconnected
	}
	return e.sendMessage(ctx, markdownMessageBody{
		MsgType:  2,
		Markdown: markdown,
		MsgID:    e.Data.ID,
	})
}

// SendImage 将公网图片 URL 交给 QQ 转存，再向本事件所在群或私聊对方发送图片。
// 两次调用使用收到事件的连接及同一个 ctx；转存失败时不发送消息。
// 转存调用失败或回执无效时返回转存的 Result 和错误，否则返回消息发送的 Result 和错误。
func (e *MessageEvent) SendImage(ctx context.Context, url string) (Result, error) {
	if e == nil || e.conn == nil {
		return Result{}, ErrDisconnected
	}
	media, upload, err := e.uploadImage(ctx, url)
	if err != nil {
		return upload, err
	}
	return e.sendMessage(ctx, mediaMessageBody{
		MsgType: 7,
		Media:   media,
		MsgID:   e.Data.ID,
	})
}
