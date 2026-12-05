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

// 请求与回执结构依据 QQ 官方群聊富媒体文档和 moemoe 0.0.8，URL 与标识均为测试值。
const imageURL = "https://example.com/image.png?name=%E5%9B%BE&size=large"
const imageUploadBody = `{"file_uuid":"file-test","file_info":"opaque-test+/=","ttl":300}`

func TestSendImageRequestsAndResult(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  int
		body    string
		passive string
	}{
		{"success", 200, `{"id":"image-reply","timestamp":"2026-11-24T12:00:00+08:00"}`, `{"used":true,"seq":1,"msg_id":"message-test"}`},
		{"send rejected", 403, `{"err_code":40034006,"message":"image rejected"}`, `{"used":true,"seq":1,"msg_id":"message-test"}`},
		{"send transport failed", 0, `{"error":"test send failure"}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend, url, ctx := newCallServer(t)
			completed := make(chan callResult, 1)
			if err := backend.OnGroupAtMessage(func(ctx context.Context, event *moemoe.MessageEvent) error {
				result, err := event.SendImage(ctx, imageURL)
				completed <- callResult{result: result, err: err}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			peer := dialCallPeer(t, ctx, url, "test-bot")
			writeEventFrame(t, ctx, peer, groupAtFrame)
			upload := nextImageUpload(t, ctx, peer)
			peer.reply(t, ctx, upload.Echo, 200, imageUploadBody, "upload-trace")
			send := peer.nextCall(t, ctx)
			if send.Type != "call" || send.Echo == "" || send.Echo == upload.Echo ||
				send.Method != http.MethodPost || send.Path != "/v2/groups/group-test/messages" ||
				string(send.Passive) != `"auto"` {
				t.Fatalf("图片发送调用不符: %+v", send)
			}
			var body map[string]json.RawMessage
			if err := json.Unmarshal(send.Body, &body); err != nil {
				t.Fatal(err)
			}
			var media map[string]string
			if err := json.Unmarshal(body["media"], &media); err != nil {
				t.Fatal(err)
			}
			if len(body) != 3 || string(body["msg_type"]) != "7" ||
				string(body["msg_id"]) != `"message-test"` || len(media) != 1 ||
				media["file_info"] != "opaque-test+/=" {
				t.Fatalf("图片发送体不符: %s", send.Body)
			}
			response := map[string]any{
				"type": "result", "echo": send.Echo, "status": tc.status,
				"body": json.RawMessage(tc.body), "trace": "image-trace",
			}
			if tc.passive != "" {
				response["passive"] = json.RawMessage(tc.passive)
			}
			if err := wsjson.Write(ctx, peer.ws, response); err != nil {
				t.Fatal(err)
			}
			got := awaitCall(t, ctx, completed)
			if got.result.Status != tc.status || string(got.result.Body) != tc.body ||
				got.result.Trace != "image-trace" || string(got.result.Passive) != tc.passive {
				t.Fatalf("未返回图片发送回执: %+v", got)
			}
			if tc.status == 200 {
				if got.err != nil {
					t.Fatal(got.err)
				}
			} else {
				var callErr *moemoe.CallError
				if !errors.As(got.err, &callErr) || callErr.Status != tc.status ||
					string(callErr.Body) != tc.body || callErr.Trace != "image-trace" ||
					string(callErr.Passive) != tc.passive ||
					!strings.Contains(got.err.Error(), "/v2/groups/group-test/messages") {
					t.Fatalf("图片发送错误丢失原因或阶段: %v", got.err)
				}
			}
			closeImageCalls(t, ctx, backend, peer)
		})
	}
}

func TestSendImageUploadFailureStopsSending(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"platform failure", 403, `{"err_code":850026,"message":"download failed"}`},
		{"robot failure", 0, `{"error":"test upload failure"}`},
		{"absent body", 204, ""},
		{"null body", 200, "null"},
		{"array body", 200, "[]"},
		{"missing file_info", 200, `{"file_uuid":"file-test","ttl":300}`},
		{"null file_info", 200, `{"file_info":null}`},
		{"empty file_info", 200, `{"file_info":""}`},
		{"invalid file_info type", 200, `{"file_info":123}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend, url, ctx := newCallServer(t)
			completed := make(chan callResult, 1)
			if err := backend.OnGroupAtMessage(func(ctx context.Context, event *moemoe.MessageEvent) error {
				result, err := event.SendImage(ctx, imageURL)
				completed <- callResult{result: result, err: err}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			peer := dialCallPeer(t, ctx, url, "test-bot")
			writeEventFrame(t, ctx, peer, groupAtFrame)
			upload := nextImageUpload(t, ctx, peer)
			peer.reply(t, ctx, upload.Echo, tc.status, tc.body, "upload-error-trace")
			got := awaitCall(t, ctx, completed)
			if got.err == nil || !strings.Contains(got.err.Error(), "/v2/groups/group-test/files") ||
				!strings.Contains(got.err.Error(), "upload-error-trace") {
				t.Fatalf("图片转存失败未返回可定位的错误: %v", got.err)
			}
			if got.result.Status != tc.status || string(got.result.Body) != tc.body ||
				got.result.Trace != "upload-error-trace" {
				t.Fatalf("转存失败未保留原始回执: %+v", got.result)
			}
			var callErr *moemoe.CallError
			if tc.status < 200 || tc.status >= 300 {
				if !errors.As(got.err, &callErr) || callErr.Status != tc.status || string(callErr.Body) != tc.body {
					t.Fatalf("转存调用错误类型或内容丢失: %v", got.err)
				}
			} else if errors.As(got.err, &callErr) {
				t.Fatalf("转存响应格式错误不应伪造 HTTP 失败: %v", got.err)
			}
			if tc.name == "invalid file_info type" {
				var typeErr *json.UnmarshalTypeError
				if !errors.As(got.err, &typeErr) {
					t.Fatalf("转存解码错误未保留原因: %v", got.err)
				}
			}
			closeImageCalls(t, ctx, backend, peer)
		})
	}
}

func TestSendImageCancellationKeepsConnection(t *testing.T) {
	for _, stage := range []string{"upload", "message"} {
		t.Run(stage, func(t *testing.T) {
			backend, url, ctx := newCallServer(t)
			started := make(chan context.CancelFunc, 1)
			completed := make(chan callResult, 1)
			if err := backend.OnGroupAtMessage(func(ctx context.Context, event *moemoe.MessageEvent) error {
				operationCtx, cancel := context.WithCancel(ctx)
				defer cancel()
				started <- cancel
				result, err := event.SendImage(operationCtx, imageURL)
				completed <- callResult{result: result, err: err}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			peer := dialCallPeer(t, ctx, url, "test-bot")
			writeEventFrame(t, ctx, peer, groupAtFrame)
			pending := nextImageUpload(t, ctx, peer)
			if stage == "message" {
				peer.reply(t, ctx, pending.Echo, 200, imageUploadBody, "upload-trace")
				pending = peer.nextCall(t, ctx)
				if pending.Path != "/v2/groups/group-test/messages" {
					t.Fatalf("转存后未进入图片发送: %+v", pending)
				}
			}
			select {
			case cancel := <-started:
				cancel()
			case <-ctx.Done():
				t.Fatal("图片操作未启动")
			}
			if got := awaitCall(t, ctx, completed); !errors.Is(got.err, context.Canceled) {
				t.Fatalf("%s 阶段未响应操作取消: %v", stage, got.err)
			}
			// 迟到的成功回执不能恢复已取消的图片操作。
			lateBody := imageUploadBody
			if stage == "message" {
				lateBody = `{"id":"late-image"}`
			}
			peer.reply(t, ctx, pending.Echo, 200, lateBody, "late-trace")
			probe := startCall(ctx, backend, "test-bot", moemoe.Call{Method: http.MethodGet, Path: "/robot/status"})
			frame := peer.nextCall(t, ctx)
			if frame.Path != "/robot/status" {
				t.Fatalf("取消后发生额外图片调用: %+v", frame)
			}
			peer.reply(t, ctx, frame.Echo, 200, `{"version":"test"}`, "")
			if got := awaitCall(t, ctx, probe); got.err != nil {
				t.Fatalf("单次取消影响了连接: %v", got.err)
			}
			closeImageCalls(t, ctx, backend, peer)
		})
	}
}

func TestSendImageUploadEndsOnReplacement(t *testing.T) {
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
	completed := make(chan callResult, 1)
	go func() {
		result, err := event.SendImage(ctx, imageURL)
		completed <- callResult{result: result, err: err}
	}()
	nextImageUpload(t, ctx, original)
	replacement := dialCallPeer(t, ctx, url, "test-bot")
	if got := awaitCall(t, ctx, completed); !errors.Is(got.err, moemoe.ErrDisconnected) {
		t.Fatalf("旧连接的图片转存未结束: %v", got.err)
	}
	probe := startCall(ctx, backend, "test-bot", moemoe.Call{Method: http.MethodGet, Path: "/robot/status"})
	frame := replacement.nextCall(t, ctx)
	if frame.Path != "/robot/status" {
		t.Fatalf("旧图片操作转移到了新连接: %+v", frame)
	}
	replacement.reply(t, ctx, frame.Echo, 200, `{"version":"replacement"}`, "")
	if got := awaitCall(t, ctx, probe); got.err != nil {
		t.Fatal(got.err)
	}
	closeImageCalls(t, ctx, backend, replacement)
}

func nextImageUpload(t *testing.T, ctx context.Context, peer callPeer) observedCall {
	t.Helper()
	frame := peer.nextCall(t, ctx)
	if frame.Type != "call" || frame.Echo == "" || frame.Method != http.MethodPost ||
		frame.Path != "/v2/groups/group-test/files" || frame.Passive != nil {
		t.Fatalf("图片转存调用不符: %+v", frame)
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(frame.Body, &body); err != nil {
		t.Fatal(err)
	}
	var url string
	if err := json.Unmarshal(body["url"], &url); err != nil {
		t.Fatal(err)
	}
	if len(body) != 3 || string(body["file_type"]) != "1" ||
		string(body["srv_send_msg"]) != "false" || url != imageURL {
		t.Fatalf("图片转存请求体不符: %s", frame.Body)
	}
	return frame
}

func closeImageCalls(t *testing.T, ctx context.Context, backend *moemoe.Server, peer callPeer) {
	t.Helper()
	if err := backend.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case _, ok := <-peer.calls:
		if ok {
			t.Fatal("图片操作产生了额外调用")
		}
	case <-ctx.Done():
		t.Fatal("关闭后测试连接未退出")
	}
}
