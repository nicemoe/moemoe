package moemoe_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/coder/websocket/wsjson"

	"github.com/nicemoe/moemoe"
)

// 请求字段依据 QQ 官方群消息文档和 moemoe 0.0.8；回执为本地模拟值。
func TestSendMarkdownRequestAndResult(t *testing.T) {
	const content = "  # 标题\r\n**原文**\n[链接](https://example.com/path?a=1&b=2)\r![图片 #100px #80px](https://example.com/image.png)\n<qqbot-at-user id=\"member-test\" />\n\\*原样\\* 🦄\t  "
	for _, tc := range []struct {
		name     string
		markdown moemoe.Markdown
		status   int
		body     string
		passive  string
	}{
		{"content", moemoe.Markdown{Content: content}, 200, `{"id":"markdown-reply"}`, `{"used":true,"seq":1,"msg_id":"message-test"}`},
		{"verify images", moemoe.Markdown{Content: content, ForceVerifyImageResource: true}, 200, `{"id":"verified-reply"}`, `{"used":true,"seq":2,"msg_id":"message-test"}`},
		{"empty content", moemoe.Markdown{}, 200, `{"id":"empty-test-reply"}`, `{"used":false}`},
		{"permission error", moemoe.Markdown{Content: content}, 403, `{"err_code":40034127,"message":"no markdown permission"}`, `{"used":true,"seq":1,"msg_id":"message-test"}`},
		{"image verification error", moemoe.Markdown{Content: content, ForceVerifyImageResource: true}, 400, `{"err_code":40034004,"message":"image transfer failed"}`, `{"used":true,"seq":1,"msg_id":"message-test"}`},
		{"robot error", moemoe.Markdown{Content: content}, 0, `{"error":"test markdown transport failure"}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend, url, ctx := newCallServer(t)
			completed := make(chan callResult, 1)
			if err := backend.OnGroupAtMessage(func(ctx context.Context, event *moemoe.MessageEvent) error {
				result, err := event.SendMarkdown(ctx, tc.markdown)
				completed <- callResult{result: result, err: err}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			peer := dialCallPeer(t, ctx, url, "test-bot")
			writeEventFrame(t, ctx, peer, groupAtFrame)
			frame := peer.nextCall(t, ctx)
			if frame.Type != "call" || frame.Echo == "" || frame.Method != http.MethodPost ||
				frame.Path != "/v2/groups/group-test/messages" || string(frame.Passive) != `"auto"` {
				t.Fatalf("Markdown 调用帧不符: %+v", frame)
			}
			var body map[string]json.RawMessage
			if err := json.Unmarshal(frame.Body, &body); err != nil {
				t.Fatal(err)
			}
			if len(body) != 3 || string(body["msg_type"]) != "2" || string(body["msg_id"]) != `"message-test"` {
				t.Fatalf("Markdown 请求体不符: %s", frame.Body)
			}
			var markdown map[string]json.RawMessage
			if err := json.Unmarshal(body["markdown"], &markdown); err != nil {
				t.Fatal(err)
			}
			var text string
			if err := json.Unmarshal(markdown["content"], &text); err != nil {
				t.Fatal(err)
			}
			if text != tc.markdown.Content {
				t.Fatalf("Markdown 正文被改变: %q", text)
			}
			if tc.markdown.ForceVerifyImageResource {
				if len(markdown) != 2 || string(markdown["force_verify_image_resource"]) != "true" {
					t.Fatalf("图片校验设置未传给平台: %s", body["markdown"])
				}
			} else if len(markdown) != 1 {
				t.Fatalf("默认 Markdown 增加了未指定字段: %s", body["markdown"])
			}

			response := map[string]any{
				"type": "result", "echo": frame.Echo, "status": tc.status,
				"body": json.RawMessage(tc.body), "trace": "markdown-trace",
			}
			if tc.passive != "" {
				response["passive"] = json.RawMessage(tc.passive)
			}
			if err := wsjson.Write(ctx, peer.ws, response); err != nil {
				t.Fatal(err)
			}
			got := awaitCall(t, ctx, completed)
			if got.result.Status != tc.status || string(got.result.Body) != tc.body ||
				got.result.Trace != "markdown-trace" || string(got.result.Passive) != tc.passive {
				t.Fatalf("Markdown 回执未原样返回: %+v", got)
			}
			if tc.status >= 200 && tc.status < 300 {
				if got.err != nil {
					t.Fatal(got.err)
				}
			} else {
				var callErr *moemoe.CallError
				if !errors.As(got.err, &callErr) || callErr.Status != tc.status ||
					string(callErr.Body) != tc.body || callErr.Trace != "markdown-trace" ||
					string(callErr.Passive) != tc.passive ||
					!strings.Contains(got.err.Error(), "POST /v2/groups/group-test/messages") {
					t.Fatalf("Markdown 发送错误丢失原因或调用现场: %v", got.err)
				}
			}
			if err := backend.Close(); err != nil {
				t.Fatal(err)
			}
			select {
			case _, ok := <-peer.calls:
				if ok {
					t.Fatal("一次 Markdown 发送产生了额外调用")
				}
			case <-ctx.Done():
				t.Fatal("关闭后测试连接未退出")
			}
		})
	}
}

func TestSendMarkdownUsesEventConnection(t *testing.T) {
	backend, url, ctx := newCallServer(t)
	received := make(chan *moemoe.MessageEvent, 1)
	if err := backend.OnGroupAtMessage(func(_ context.Context, event *moemoe.MessageEvent) error {
		received <- event
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	original := dialCallPeer(t, ctx, url, "test-bot")
	writeEventFrame(t, ctx, original, groupAtFrame)
	event := receiveMessage(t, ctx, received)
	replacement := dialCallPeer(t, ctx, url, "test-bot")
	if _, err := event.SendMarkdown(ctx, moemoe.Markdown{Content: "**旧事件**"}); !errors.Is(err, moemoe.ErrDisconnected) {
		t.Fatalf("旧事件应返回原连接的断线错误: %v", err)
	}
	probe := startCall(ctx, backend, "test-bot", moemoe.Call{Method: http.MethodGet, Path: "/robot/status"})
	frame := replacement.nextCall(t, ctx)
	if frame.Method != http.MethodGet || frame.Path != "/robot/status" || frame.Passive != nil {
		t.Fatalf("旧 Markdown 操作转移到了新连接: %+v", frame)
	}
	replacement.reply(t, ctx, frame.Echo, 200, `{"version":"replacement"}`, "")
	if got := awaitCall(t, ctx, probe); got.err != nil {
		t.Fatal(got.err)
	}
}
