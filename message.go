package moemoe

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

// SendText 向本事件所在群发送文本，携带 Data.ID 作为 msg_id。
// robot 根据 passive:"auto" 处理被动凭据和回复序号，实际使用情况保留在 Result.Passive。
// 发送使用收到事件的连接及传入的 ctx，返回对应回执或调用错误。
func (e *GroupAtMessage) SendText(ctx context.Context, text string) (Result, error) {
	body, err := json.Marshal(struct {
		Content string `json:"content"`
		MsgType int    `json:"msg_type"`
		MsgID   string `json:"msg_id"`
	}{
		Content: text,
		MsgType: 0,
		MsgID:   e.Data.ID,
	})
	if err != nil {
		return Result{}, fmt.Errorf("编码文本消息: %w", err)
	}
	return e.Call(ctx, Call{
		Method:  http.MethodPost,
		Path:    "/v2/groups/" + e.Data.GroupOpenID + "/messages",
		Body:    body,
		Passive: "auto",
	})
}

// Markdown 是独立 Markdown 消息的正文与平台图片校验设置。
type Markdown struct {
	Content string `json:"content"`
	// ForceVerifyImageResource 为 true 时要求 QQ 在图片转存失败时拒绝整条消息。
	// false 时省略该字段，沿用平台默认行为。
	ForceVerifyImageResource bool `json:"force_verify_image_resource,omitempty"`
}

// SendMarkdown 向本事件所在群发送一条 Markdown 消息，正文原样传给 QQ。
// 使用事件原连接及传入的 ctx，msg_id 和 passive 规则同 SendText，返回对应回执或调用错误。
func (e *GroupAtMessage) SendMarkdown(ctx context.Context, markdown Markdown) (Result, error) {
	body, err := json.Marshal(struct {
		MsgType  int      `json:"msg_type"`
		Markdown Markdown `json:"markdown"`
		MsgID    string   `json:"msg_id"`
	}{
		MsgType:  2,
		Markdown: markdown,
		MsgID:    e.Data.ID,
	})
	if err != nil {
		return Result{}, fmt.Errorf("编码 Markdown 消息: %w", err)
	}
	return e.Call(ctx, Call{
		Method:  http.MethodPost,
		Path:    "/v2/groups/" + e.Data.GroupOpenID + "/messages",
		Body:    body,
		Passive: "auto",
	})
}

type mediaInfo struct {
	FileInfo string `json:"file_info"`
}

// SendImage 将公网图片 URL 交给 QQ 转存，再向本事件所在群发送图片。
// 两次调用使用收到事件的连接及同一个 ctx；转存失败时不发送消息。
// 转存调用失败或回执无效时返回转存的 Result 和错误，否则返回消息发送的 Result 和错误。
func (e *GroupAtMessage) SendImage(ctx context.Context, url string) (Result, error) {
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
		return Result{}, fmt.Errorf("编码图片转存请求: %w", err)
	}
	path := "/v2/groups/" + e.Data.GroupOpenID + "/files"
	upload, err := e.Call(ctx, Call{Method: http.MethodPost, Path: path, Body: body})
	if err != nil {
		return upload, err
	}

	var media mediaInfo
	if err := json.Unmarshal(upload.Body, &media); err != nil {
		return upload, fmt.Errorf("解码 %s 图片转存回执（status=%d trace=%q）: %w", path, upload.Status, upload.Trace, err)
	}
	if media.FileInfo == "" {
		return upload, fmt.Errorf("%s 图片转存回执缺少有效的 file_info（status=%d trace=%q）", path, upload.Status, upload.Trace)
	}

	body, err = json.Marshal(struct {
		MsgType int       `json:"msg_type"`
		Media   mediaInfo `json:"media"`
		MsgID   string    `json:"msg_id"`
	}{
		MsgType: 7,
		Media:   media,
		MsgID:   e.Data.ID,
	})
	if err != nil {
		return upload, fmt.Errorf("编码图片消息: %w", err)
	}
	return e.Call(ctx, Call{
		Method:  http.MethodPost,
		Path:    "/v2/groups/" + e.Data.GroupOpenID + "/messages",
		Body:    body,
		Passive: "auto",
	})
}
