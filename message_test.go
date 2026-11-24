package moemoe_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/coder/websocket/wsjson"

	"moemoe"
)

// 请求与回执字段依据 robot/PROTOCOL.md 的文本回复样本，凭据使用行为依据 relay_test.go。
func TestSendTextRequestAndResult(t *testing.T) {
	const exactText = "  你好 \"世界\"\\\n<@bot-openid> 🦄\t  "
	for _, tc := range []struct {
		name    string
		text    string
		status  int
		body    string
		passive string
	}{
		{"text", exactText, 200, `{"id":"sent-test","timestamp":"test-time"}`, `{"used":true,"seq":1,"msg_id":"message-test"}`},
		{"empty text", "", 200, `{"id":"sent-test"}`, `{"used":false}`},
		{"platform error", "被拒的文本", 403, `{"err_code":40034006,"message":"message rejected"}`, `{"used":true,"seq":2,"msg_id":"message-test"}`},
		{"robot error", "未能发送的文本", 0, `{"error":"test transport failure"}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend, url, ctx := newCallServer(t)
			completed := make(chan callResult, 1)
			if err := backend.OnGroupAtMessage(func(ctx context.Context, event *moemoe.GroupAtMessage) error {
				result, err := event.SendText(ctx, tc.text)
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
				t.Fatalf("文本调用帧不符: %+v", frame)
			}
			var body map[string]json.RawMessage
			if err := json.Unmarshal(frame.Body, &body); err != nil {
				t.Fatal(err)
			}
			var content string
			if err := json.Unmarshal(body["content"], &content); err != nil {
				t.Fatal(err)
			}
			if len(body) != 3 || string(body["msg_type"]) != "0" ||
				string(body["msg_id"]) != `"message-test"` || content != tc.text {
				t.Fatalf("文本请求体不符: %s", frame.Body)
			}

			response := map[string]any{
				"type": "result", "echo": frame.Echo, "status": tc.status,
				"body": json.RawMessage(tc.body), "trace": "text-test-trace",
			}
			if tc.passive != "" {
				response["passive"] = json.RawMessage(tc.passive)
			}
			if err := wsjson.Write(ctx, peer.ws, response); err != nil {
				t.Fatal(err)
			}
			got := awaitCall(t, ctx, completed)
			if got.result.Status != tc.status || string(got.result.Body) != tc.body ||
				got.result.Trace != "text-test-trace" || string(got.result.Passive) != tc.passive {
				t.Fatalf("文本回执被改变: %+v", got.result)
			}
			if tc.passive == "" && got.result.Passive != nil {
				t.Fatalf("省略的 passive 应保留为 nil: %s", got.result.Passive)
			}
			if tc.status >= 200 && tc.status < 300 {
				if got.err != nil {
					t.Fatal(got.err)
				}
			} else {
				var callErr *moemoe.CallError
				if !errors.As(got.err, &callErr) || callErr.Status != tc.status ||
					string(callErr.Body) != tc.body || callErr.Trace != "text-test-trace" ||
					string(callErr.Passive) != tc.passive ||
					!strings.Contains(got.err.Error(), "POST /v2/groups/group-test/messages") {
					t.Fatalf("发送失败未保留调用现场和回执: %v", got.err)
				}
			}

			if err := backend.Close(); err != nil {
				t.Fatal(err)
			}
			select {
			case _, ok := <-peer.calls:
				if ok {
					t.Fatal("一次文本发送产生了额外调用")
				}
			case <-ctx.Done():
				t.Fatal("关闭后测试连接未退出")
			}
		})
	}
}

func TestSendTextUsesEventConnection(t *testing.T) {
	backend, url, ctx := newCallServer(t)
	received := make(chan *moemoe.GroupAtMessage, 1)
	if err := backend.OnGroupAtMessage(func(_ context.Context, event *moemoe.GroupAtMessage) error {
		received <- event
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	original := dialCallPeer(t, ctx, url, "test-bot")
	writeEventFrame(t, ctx, original, groupAtFrame)
	event := receiveGroupAt(t, ctx, received)

	replacement := dialCallPeer(t, ctx, url, "test-bot")
	if _, err := event.SendText(ctx, "旧事件回复"); !errors.Is(err, moemoe.ErrDisconnected) {
		t.Fatalf("旧事件应返回原连接的断线错误: %v", err)
	}

	done := startCall(ctx, backend, "test-bot", moemoe.Call{Method: http.MethodGet, Path: "/robot/status"})
	frame := replacement.nextCall(t, ctx)
	if frame.Method != http.MethodGet || frame.Path != "/robot/status" || frame.Passive != nil {
		t.Fatalf("新连接收到非预期调用: %+v", frame)
	}
	replacement.reply(t, ctx, frame.Echo, 200, `{"version":"test"}`, "")
	if got := awaitCall(t, ctx, done); got.err != nil {
		t.Fatalf("新连接不可调用: %v", got.err)
	}
}
