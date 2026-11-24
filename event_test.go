package moemoe_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/coder/websocket"

	"moemoe"
)

// 字段来自 robot 的 PROTOCOL.md、wire/frame_test.go、main.go 和 moemoe 的事件样本，标识均为测试值。
const groupAtPayload = `{"id":"event-test","op":0,"s":42,"t":"GROUP_AT_MESSAGE_CREATE","d":{"id":"message-test","group_openid":"group-test","content":" <@bot-openid> /ping ","author":{"id":"sender-test","member_openid":"member-test","nickname":"个人昵称","member_nickname":"群名片"},"nullable":null,"zero":0},"new_field":9007199254740993}`

const groupAtFrame = `{"type":"event","app_id":"event-app","payload":` + groupAtPayload + `}`

const readyFrame = `{"type":"robot","event":"ready","data":{"bot":"test-bot","app_id":"ready-app","name":"测试机器人","gateway_id":"gateway-test","openid":"bot-openid","version":"test"}}`

func TestGroupAtMessageKeepsPayloadAndCallsOnReceivingConnection(t *testing.T) {
	backend, url, ctx := newCallServer(t)
	received := make(chan *moemoe.GroupAtMessage, 2)
	completed := make(chan callResult, 1)
	if err := backend.OnGroupAtMessage(func(ctx context.Context, event *moemoe.GroupAtMessage) error {
		received <- event
		if event.ID == "event-second" {
			return nil
		}
		result, err := event.Call(ctx, moemoe.Call{Method: http.MethodGet, Path: "/robot/status"})
		completed <- callResult{result: result, err: err}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	peer := dialCallPeer(t, ctx, url, "test-bot")
	writeEventFrame(t, ctx, peer, readyFrame)
	writeEventFrame(t, ctx, peer, groupAtFrame)
	call := peer.nextCall(t, ctx)

	first := receiveGroupAt(t, ctx, received)
	if first.Bot.ID != "test-bot" || first.Bot.AppID != "event-app" ||
		first.Bot.Name != "测试机器人" || first.Bot.OpenID != "bot-openid" {
		t.Fatalf("机器人身份不符: %+v", first.Bot)
	}
	if first.ID != "event-test" || first.Seq == nil || *first.Seq != 42 ||
		first.Data.ID != "message-test" || first.Data.GroupOpenID != "group-test" {
		t.Fatalf("事件、消息或群标识不符: %+v", first)
	}
	if first.Data.Content != " <@bot-openid> /ping " ||
		first.Data.Author.ID != "sender-test" || first.Data.Author.MemberOpenID != "member-test" ||
		first.Data.Author.Nickname != "个人昵称" || first.Data.Author.MemberNickname != "群名片" {
		t.Fatalf("正文或发送者字段被改变: %+v", first.Data)
	}
	if string(first.Payload) != groupAtPayload {
		t.Fatalf("完整 payload 被改变: %s", first.Payload)
	}
	var ready struct {
		AppID     string `json:"app_id"`
		GatewayID string `json:"gateway_id"`
	}
	if err := json.Unmarshal(first.Bot.Ready, &ready); err != nil {
		t.Fatal(err)
	}
	if ready.AppID != "ready-app" || ready.GatewayID != "gateway-test" {
		t.Fatalf("ready 原文不符: %s", first.Bot.Ready)
	}

	// 第一条回调仍在等回执时，读取循环必须能处理状态和下一条事件。
	writeEventFrame(t, ctx, peer, strings.Replace(readyFrame, "测试机器人", "更新名称", 1))
	writeEventFrame(t, ctx, peer, strings.Replace(groupAtFrame, "event-test", "event-second", 1))
	second := receiveGroupAt(t, ctx, received)
	if second.Bot.Name != "更新名称" || first.Bot.Name != "测试机器人" {
		t.Fatal("ready 更新未生效，或改变了已交给回调的快照")
	}
	if call.Method != http.MethodGet || call.Path != "/robot/status" {
		t.Fatalf("回调发出的调用不符: %+v", call)
	}
	peer.reply(t, ctx, call.Echo, 200, `{"version":"test"}`, "")
	if got := awaitCall(t, ctx, completed); got.err != nil || string(got.result.Body) != `{"version":"test"}` {
		t.Fatalf("回调未收到回执: %+v", got)
	}
}

func TestGroupAtMessageCanPrecedeReady(t *testing.T) {
	backend, url, ctx := newCallServer(t)
	received := make(chan *moemoe.GroupAtMessage, 2)
	if err := backend.OnGroupAtMessage(func(_ context.Context, event *moemoe.GroupAtMessage) error {
		received <- event
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	peer := dialCallPeer(t, ctx, url, "test-bot")
	frame := strings.Replace(groupAtFrame, `"s":42,`, "", 1)
	frame = strings.Replace(frame, `"id":"sender-test",`, "", 1)
	writeEventFrame(t, ctx, peer, frame)
	event := receiveGroupAt(t, ctx, received)
	if event.Bot.ID != "test-bot" || event.Bot.AppID != "event-app" ||
		event.Bot.Ready != nil || event.Bot.OpenID != "" || event.Seq != nil ||
		event.Data.Author.ID != "" || event.Data.Author.MemberOpenID != "member-test" {
		t.Fatalf("ready 之前的身份或缺失字段不符: %+v", event)
	}

	writeEventFrame(t, ctx, peer, readyFrame)
	writeEventFrame(t, ctx, peer, groupAtFrame)
	after := receiveGroupAt(t, ctx, received)
	if after.Bot.OpenID != "bot-openid" || event.Bot.OpenID != "" || event.Bot.Ready != nil {
		t.Fatal("状态更新应体现在后续事件的身份快照中")
	}
}

func TestGroupAtCallbackEndsWithItsConnection(t *testing.T) {
	for _, action := range []string{"disconnect", "replace", "shutdown"} {
		t.Run(action, func(t *testing.T) {
			backend, url, ctx := newCallServer(t)
			type runningEvent struct {
				event *moemoe.GroupAtMessage
				ctx   context.Context
			}
			started := make(chan runningEvent, 1)
			canceled := make(chan error, 1)
			finished := make(chan struct{})
			release := make(chan struct{}, 1)
			defer close(release)
			if err := backend.OnGroupAtMessage(func(callbackCtx context.Context, event *moemoe.GroupAtMessage) error {
				started <- runningEvent{event, callbackCtx}
				<-callbackCtx.Done()
				canceled <- context.Cause(callbackCtx)
				select {
				case <-release:
				case <-ctx.Done():
				}
				close(finished)
				return callbackCtx.Err()
			}); err != nil {
				t.Fatal(err)
			}
			peer := dialCallPeer(t, ctx, url, "test-bot")
			writeEventFrame(t, ctx, peer, groupAtFrame)
			var running runningEvent
			select {
			case running = <-started:
			case <-ctx.Done():
				t.Fatal("回调未启动")
			}

			closeDone := make(chan error, 1)
			var replacement callPeer
			switch action {
			case "disconnect":
				if err := peer.ws.Close(websocket.StatusNormalClosure, ""); err != nil {
					t.Fatal(err)
				}
			case "replace":
				replacement = dialCallPeer(t, ctx, url, "test-bot")
			case "shutdown":
				go func() { closeDone <- backend.Close() }()
			}
			select {
			case cause := <-canceled:
				if !errors.Is(cause, moemoe.ErrDisconnected) || running.ctx.Err() == nil {
					t.Fatalf("回调未收到连接取消原因: %v", cause)
				}
			case <-ctx.Done():
				t.Fatal("回调未随连接取消")
			}

			// 即使调用方传入仍有效的 context，旧事件也只能使用已结束的旧连接。
			_, err := running.event.Call(ctx, moemoe.Call{Method: http.MethodGet, Path: "/robot/status"})
			if !errors.Is(err, moemoe.ErrDisconnected) {
				t.Fatalf("旧事件调用应返回断线原因: %v", err)
			}
			if action == "replace" {
				request := startCall(ctx, backend, "test-bot", moemoe.Call{Method: http.MethodGet, Path: "/robot/status"})
				frame := replacement.nextCall(t, ctx)
				replacement.reply(t, ctx, frame.Echo, 200, `{"version":"new"}`, "")
				if got := awaitCall(t, ctx, request); got.err != nil {
					t.Fatalf("替换后的连接不可调用: %v", got.err)
				}
			}
			if action == "shutdown" {
				select {
				case err := <-closeDone:
					t.Fatalf("回调尚未完成清理，Close 已返回: %v", err)
				default:
				}
			}
			release <- struct{}{}
			select {
			case <-finished:
			case <-ctx.Done():
				t.Fatal("回调未退出")
			}
			if action == "shutdown" {
				select {
				case err := <-closeDone:
					if err != nil {
						t.Fatal(err)
					}
				case <-ctx.Done():
					t.Fatal("回调退出后 Close 未返回")
				}
			}
		})
	}
}

func TestInvalidEventEndsPendingCalls(t *testing.T) {
	for _, tc := range []struct {
		name  string
		frame string
		part  string
	}{
		{"ready without app ID", `{"type":"robot","event":"ready","data":{}}`, "app_id"},
		{"null ready data", `{"type":"robot","event":"ready","data":null}`, "ready.data"},
		{"event without app ID", strings.Replace(groupAtFrame, `"app_id":"event-app",`, "", 1), "app_id"},
		{"null payload", `{"type":"event","app_id":"test-app","payload":null}`, "payload"},
		{"event without type", `{"type":"event","app_id":"test-app","payload":{"d":{}}}`, " t"},
		{"null data", `{"type":"event","app_id":"test-app","payload":{"t":"GROUP_AT_MESSAGE_CREATE","d":null}}`, " d"},
		{"message without ID", strings.Replace(groupAtFrame, `"id":"message-test",`, "", 1), "id"},
		{"invalid content", strings.Replace(groupAtFrame, `"content":" <@bot-openid> /ping "`, `"content":123`, 1), "content"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend, url, ctx := newCallServer(t)
			received := make(chan *moemoe.GroupAtMessage, 1)
			if err := backend.OnGroupAtMessage(func(_ context.Context, event *moemoe.GroupAtMessage) error {
				received <- event
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			peer := dialCallPeer(t, ctx, url, "test-bot")
			pending := startCall(ctx, backend, "test-bot", moemoe.Call{Method: http.MethodGet, Path: "/robot/status"})
			peer.nextCall(t, ctx)
			writeEventFrame(t, ctx, peer, tc.frame)
			got := awaitCall(t, ctx, pending)
			if !errors.Is(got.err, moemoe.ErrDisconnected) || !strings.Contains(got.err.Error(), tc.part) {
				t.Fatalf("格式错误未结束调用或丢失原因: %v", got.err)
			}
			if err := backend.Close(); err != nil {
				t.Fatal(err)
			}
			select {
			case <-received:
				t.Fatal("格式错误的帧进入了事件回调")
			default:
			}
		})
	}
}

func TestGroupAtCallbackFailuresAreReported(t *testing.T) {
	var logs bytes.Buffer
	previousLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	defer slog.SetDefault(previousLogger)

	backend, url, ctx := newCallServer(t)
	called := make(chan struct{}, 2)
	for _, handler := range []func(context.Context, *moemoe.GroupAtMessage) error{
		func(context.Context, *moemoe.GroupAtMessage) error {
			called <- struct{}{}
			return errors.New("test-handler-error")
		},
		func(context.Context, *moemoe.GroupAtMessage) error {
			called <- struct{}{}
			panic("test-handler-panic")
		},
	} {
		if err := backend.OnGroupAtMessage(handler); err != nil {
			t.Fatal(err)
		}
	}
	peer := dialCallPeer(t, ctx, url, "test-bot")
	writeEventFrame(t, ctx, peer, groupAtFrame)
	if err := peer.ws.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		select {
		case <-called:
		case <-ctx.Done():
			t.Fatal("回调未执行")
		}
	}
	if err := peer.ws.Close(websocket.StatusNormalClosure, ""); err != nil {
		t.Fatal(err)
	}
	if err := backend.Close(); err != nil {
		t.Fatal(err)
	}
	output := logs.String()
	if strings.Count(output, `"error":"test-handler-error"`) != 1 ||
		strings.Count(output, `"panic":"test-handler-panic"`) != 1 ||
		!strings.Contains(output, `"stack":`) {
		t.Fatalf("回调失败未各记录一次错误及 panic 堆栈: %s", output)
	}
}

func writeEventFrame(t *testing.T, ctx context.Context, peer callPeer, frame string) {
	t.Helper()
	if err := peer.ws.Write(ctx, websocket.MessageText, []byte(frame)); err != nil {
		t.Fatal(err)
	}
}

func receiveGroupAt(t *testing.T, ctx context.Context, received <-chan *moemoe.GroupAtMessage) *moemoe.GroupAtMessage {
	t.Helper()
	select {
	case event := <-received:
		return event
	case <-ctx.Done():
		t.Fatal("未收到群 @ 消息回调")
		return nil
	}
}
