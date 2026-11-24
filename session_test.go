package moemoe_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"moemoe"
)

func TestSessionsMatchBeforeCommandsAndCallbacks(t *testing.T) {
	backend, url, ctx := newCallServer(t)
	observed := make(chan *moemoe.GroupAtMessage, 16)
	commandIDs := make(chan string, 8)
	if err := backend.OnGroupAtMessage(func(_ context.Context, event *moemoe.GroupAtMessage) error {
		observed <- event
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := backend.OnCommand("caught", func(_ context.Context, event *moemoe.GroupAtMessage, _ string) error {
		commandIDs <- event.Data.ID
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	peer := dialCallPeer(t, ctx, url, "test-bot")
	other := dialCallPeer(t, ctx, url, "other-bot")
	writeEventFrame(t, ctx, peer, readyFrame)
	writeEventFrame(t, ctx, peer, groupAtFrame)
	seed := receiveGroupAt(t, ctx, observed)
	// scene 先注册，仍必须让 user 优先；同一 user 按注册顺序找首个匹配。
	scene := captureSession(t, ctx, seed, "scene", nil)
	rejected := captureSession(t, ctx, seed, "user", func(*moemoe.GroupAtMessage) bool { return false })
	match := func(event *moemoe.GroupAtMessage) bool { return strings.HasPrefix(event.Data.Content, "/caught") }
	first := captureSession(t, ctx, seed, "user", match)
	second := captureSession(t, ctx, seed, "user", match)
	for _, id := range []string{"first", "second"} {
		message := seed.Data
		message.ID, message.Content = id, "/caught 42"
		writeSessionMessage(t, ctx, peer, message)
	}
	for _, id := range []string{"first", "second"} {
		reply, err := first.Wait(ctx)
		if err != nil || reply.Data.ID != id || reply.Bot.OpenID != "bot-openid" || reply.Seq == nil || *reply.Seq != 42 {
			t.Fatalf("首个匹配会话未按序收到事件快照: %+v, %v", reply, err)
		}
	}
	first.Close()
	message := seed.Data
	message.ID, message.Content = "next-session", "/caught 43"
	writeSessionMessage(t, ctx, peer, message)
	reply, err := second.Wait(ctx)
	if err != nil || reply.Data.ID != message.ID {
		t.Fatalf("首个会话关闭后未交给下一个: %+v, %v", reply, err)
	}
	// 会话返回的消息仍使用它自己的消息凭据和接收连接。
	completed := make(chan callResult, 1)
	go func() {
		result, err := reply.SendText(ctx, "收到")
		completed <- callResult{result, err}
	}()
	call := peer.nextCall(t, ctx)
	if call.Method != http.MethodPost || !strings.Contains(string(call.Body), `"msg_id":"next-session"`) {
		t.Fatalf("会话回复使用了错误的事件: %+v", call)
	}
	peer.reply(t, ctx, call.Echo, 200, `{"id":"reply"}`, "")
	if got := awaitCall(t, ctx, completed); got.err != nil {
		t.Fatal(got.err)
	}
	message.ID, message.Content = "other-user", "hello"
	message.Author.ID = "another-user" // member_openid 相同，也不能合并两个 author.id。
	writeSessionMessage(t, ctx, peer, message)
	if got, err := scene.Wait(ctx); err != nil || got.Data.ID != "other-user" {
		t.Fatalf("其他用户未交给 scene: %+v, %v", got, err)
	}
	message = seed.Data
	message.ID, message.GroupOpenID, message.Content = "other-group", "other-group", "hello"
	writeSessionMessage(t, ctx, peer, message)
	if got := receiveGroupAt(t, ctx, observed); got.Data.ID != "other-group" {
		t.Fatalf("不同群被会话消费: %+v", got)
	}
	message = seed.Data
	message.ID, message.Content = "other-connection", "hello"
	writeSessionMessage(t, ctx, other, message)
	if got := receiveGroupAt(t, ctx, observed); got.Data.ID != "other-connection" || got.Bot.ID != "other-bot" {
		t.Fatalf("不同连接被会话消费: %+v", got)
	}
	scene.Close()
	second.Close()
	message.ID, message.Content = "unmatched", "/caught 44"
	writeSessionMessage(t, ctx, peer, message)
	if got := receiveGroupAt(t, ctx, observed); got.Data.ID != "unmatched" {
		t.Fatalf("匹配函数拒绝后未继续分发: %+v", got)
	}
	rejected.Close()
	if err := backend.Close(); err != nil {
		t.Fatal(err)
	}
	close(commandIDs)
	var ids []string
	for id := range commandIDs {
		ids = append(ids, id)
	}
	if !slices.Equal(ids, []string{"unmatched"}) {
		t.Fatalf("会话已消费的消息仍进入命令: %q", ids)
	}
	if len(observed) != 0 {
		t.Fatal("会话已消费的消息仍进入普通回调")
	}
}

func TestSessionUsesMemberOpenIDWhenAuthorIDIsAbsent(t *testing.T) {
	backend, url, ctx := newCallServer(t)
	observed := make(chan *moemoe.GroupAtMessage, 4)
	if err := backend.OnGroupAtMessage(func(_ context.Context, event *moemoe.GroupAtMessage) error {
		observed <- event
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	peer := dialCallPeer(t, ctx, url, "test-bot")
	writeEventFrame(t, ctx, peer, strings.Replace(groupAtFrame, `"id":"sender-test",`, "", 1))
	seed := receiveGroupAt(t, ctx, observed)
	session := captureSession(t, ctx, seed, "user", nil)
	message := seed.Data
	message.ID, message.Author.MemberOpenID = "other-member", "other-member"
	writeSessionMessage(t, ctx, peer, message)
	if got := receiveGroupAt(t, ctx, observed); got.Data.ID != "other-member" {
		t.Fatal("不同 member_openid 被合并")
	}
	message.ID, message.Author.MemberOpenID = "same-member", "member-test"
	writeSessionMessage(t, ctx, peer, message)
	if got, err := session.Wait(ctx); err != nil || got.Data.ID != "same-member" {
		t.Fatalf("未按 member_openid 匹配: %+v, %v", got, err)
	}
}

func TestSessionEndsWithConnection(t *testing.T) {
	for _, action := range []string{"disconnect", "replace", "shutdown"} {
		t.Run(action, func(t *testing.T) {
			backend, url, ctx := newCallServer(t)
			observed := make(chan *moemoe.GroupAtMessage, 2)
			if err := backend.OnGroupAtMessage(func(_ context.Context, event *moemoe.GroupAtMessage) error {
				observed <- event
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			peer := dialCallPeer(t, ctx, url, "test-bot")
			writeEventFrame(t, ctx, peer, groupAtFrame)
			seed := receiveGroupAt(t, ctx, observed)
			session := captureSession(t, ctx, seed, "user", nil)
			done := make(chan error, 1)
			go func() {
				_, err := session.Wait(ctx)
				done <- err
			}()
			var replacement callPeer
			switch action {
			case "disconnect":
				if err := peer.ws.Close(websocket.StatusNormalClosure, ""); err != nil {
					t.Fatal(err)
				}
			case "replace":
				replacement = dialCallPeer(t, ctx, url, "test-bot")
			case "shutdown":
				if err := backend.Close(); err != nil {
					t.Fatal(err)
				}
			}
			select {
			case err := <-done:
				if !errors.Is(err, moemoe.ErrDisconnected) {
					t.Fatalf("等待未收到原连接断线原因: %v", err)
				}
			case <-ctx.Done():
				t.Fatal("断线没有唤醒会话")
			}
			if _, err := seed.Capture(ctx, "user", time.Minute, nil); !errors.Is(err, moemoe.ErrDisconnected) {
				t.Fatalf("旧事件还能创建会话: %v", err)
			}
			if action == "replace" {
				writeEventFrame(t, ctx, replacement, groupAtFrame)
				fresh := receiveGroupAt(t, ctx, observed)
				next := captureSession(t, ctx, fresh, "user", nil)
				writeEventFrame(t, ctx, replacement, groupAtFrame)
				if _, err := next.Wait(ctx); err != nil {
					t.Fatalf("旧连接清理影响了新连接会话: %v", err)
				}
			}
		})
	}
}

func TestSessionOwnerCallbackReturnClosesSession(t *testing.T) {
	backend, url, ctx := newCallServer(t)
	type ownedSession struct {
		session *moemoe.Session
		ctx     context.Context
	}
	created := make(chan ownedSession, 1)
	if err := backend.OnCommand("ping", func(owner context.Context, event *moemoe.GroupAtMessage, _ string) error {
		session, err := event.Capture(owner, "user", time.Minute, nil)
		if err != nil {
			return err
		}
		created <- ownedSession{session, owner}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	peer := dialCallPeer(t, ctx, url, "test-bot")
	writeEventFrame(t, ctx, peer, readyFrame)
	writeEventFrame(t, ctx, peer, groupAtFrame)
	select {
	case owned := <-created:
		select {
		case <-owned.ctx.Done():
		case <-ctx.Done():
			t.Fatal("回调返回后其 context 未结束")
		}
		if _, err := owned.session.Wait(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("所属回调返回后会话未取消: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("命令未创建会话")
	}
}

func TestPromptTextCapturesRepliesBeforeSendReceipt(t *testing.T) {
	backend, url, ctx := newCallServer(t)
	observed := make(chan *moemoe.GroupAtMessage, 8)
	type outcome struct {
		event *moemoe.GroupAtMessage
		err   error
	}
	completed := make(chan outcome, 1)
	if err := backend.OnCommand("ask", func(owner context.Context, event *moemoe.GroupAtMessage, _ string) error {
		reply, err := event.PromptText(owner, "请回复确认", "user", 15*time.Millisecond,
			func(reply *moemoe.GroupAtMessage) bool { return reply.Data.Content == "确认" })
		completed <- outcome{reply, err}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := backend.OnGroupAtMessage(func(_ context.Context, event *moemoe.GroupAtMessage) error {
		observed <- event
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	peer := dialCallPeer(t, ctx, url, "test-bot")
	writeEventFrame(t, ctx, peer, readyFrame)
	writeEventFrame(t, ctx, peer, strings.Replace(groupAtFrame, "/ping", "/ask", 1))
	seed := receiveGroupAt(t, ctx, observed)
	call := peer.nextCall(t, ctx)
	var body struct {
		Content string `json:"content"`
		MsgID   string `json:"msg_id"`
		MsgType int    `json:"msg_type"`
	}
	if err := json.Unmarshal(call.Body, &body); err != nil {
		t.Fatal(err)
	}
	if call.Method != http.MethodPost || call.Path != "/v2/groups/group-test/messages" ||
		string(call.Passive) != `"auto"` || body.Content != "请回复确认" || body.MsgID != seed.Data.ID || body.MsgType != 0 {
		t.Fatalf("提问发送体不符: %+v body=%s", call, call.Body)
	}
	message := seed.Data
	message.ID, message.Content = "unmatched", "其他内容"
	writeSessionMessage(t, ctx, peer, message)
	if got := receiveGroupAt(t, ctx, observed); got.Data.ID != "unmatched" {
		t.Fatalf("筛选未通过的消息未继续分发: %+v", got)
	}
	message.ID, message.Content = "early-reply", "确认"
	writeSessionMessage(t, ctx, peer, message)
	if err := peer.ws.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	// 尚无发送回执，超过会话的单次等待时长也不能丢掉提前到达的回复。
	<-time.After(35 * time.Millisecond)
	peer.reply(t, ctx, call.Echo, 200, `{"id":"question"}`, "")
	select {
	case got := <-completed:
		if got.err != nil || got.event == nil || got.event.Data.ID != "early-reply" {
			t.Fatalf("回复先于发送回执时丢失消息: %+v", got)
		}
	case <-ctx.Done():
		t.Fatal("提问未结束")
	}
	if err := backend.Close(); err != nil {
		t.Fatal(err)
	}
	if len(observed) != 0 {
		t.Fatal("被提问会话消费的回复仍进入普通回调")
	}
	if _, ok := <-peer.calls; ok {
		t.Fatal("提问额外发送了消息")
	}
}

func TestPromptTextFailureTimeoutAndCancellation(t *testing.T) {
	for _, action := range []string{"send failure", "timeout", "cancel"} {
		t.Run(action, func(t *testing.T) {
			backend, url, ctx := newCallServer(t)
			observed := make(chan *moemoe.GroupAtMessage, 4)
			done := make(chan error, 1)
			cancelPrompt := make(chan context.CancelFunc, 1)
			if err := backend.OnCommand("ask", func(owner context.Context, event *moemoe.GroupAtMessage, _ string) error {
				promptCtx, cancel := context.WithCancel(owner)
				defer cancel()
				cancelPrompt <- cancel
				timeout := time.Second
				if action == "timeout" {
					timeout = 10 * time.Millisecond
				}
				_, err := event.PromptText(promptCtx, "question", "user", timeout, nil)
				done <- err
				return nil // 本测试在调用方断言错误，框架不生成群提示。
			}); err != nil {
				t.Fatal(err)
			}
			if err := backend.OnGroupAtMessage(func(_ context.Context, event *moemoe.GroupAtMessage) error {
				observed <- event
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			peer := dialCallPeer(t, ctx, url, "test-bot")
			writeEventFrame(t, ctx, peer, readyFrame)
			writeEventFrame(t, ctx, peer, strings.Replace(groupAtFrame, "/ping", "/ask", 1))
			seed := receiveGroupAt(t, ctx, observed)
			call := peer.nextCall(t, ctx)
			if action == "send failure" {
				peer.reply(t, ctx, call.Echo, 403, `{"err_code":123,"message":"forbidden"}`, "prompt-trace")
			} else {
				peer.reply(t, ctx, call.Echo, 200, `{"id":"question"}`, "")
				if action == "cancel" {
					(<-cancelPrompt)()
				}
			}
			select {
			case err := <-done:
				if action == "send failure" {
					var callErr *moemoe.CallError
					if !errors.As(err, &callErr) || callErr.Status != 403 || callErr.Trace != "prompt-trace" || !strings.Contains(err.Error(), "err_code=123") {
						t.Fatalf("提问失败丢失平台错误: %v", err)
					}
				} else if action == "timeout" && !errors.Is(err, context.DeadlineExceeded) || action == "cancel" && !errors.Is(err, context.Canceled) {
					t.Fatalf("提问未返回超时或取消原因: %v", err)
				}
			case <-ctx.Done():
				t.Fatal("提问失败没有结束等待")
			}
			message := seed.Data
			message.ID, message.Content = "after-prompt", "后续消息"
			writeSessionMessage(t, ctx, peer, message)
			if got := receiveGroupAt(t, ctx, observed); got.Data.ID != "after-prompt" {
				t.Fatalf("提问结束后会话仍消费消息: %+v", got)
			}
			// 单次会话超时或取消不能关闭 WebSocket 或影响后续调用。
			pending := startCall(ctx, backend, "test-bot", moemoe.Call{Method: http.MethodGet, Path: "/robot/status"})
			check := peer.nextCall(t, ctx)
			peer.reply(t, ctx, check.Echo, 200, `{"version":"ok"}`, "")
			if got := awaitCall(t, ctx, pending); got.err != nil {
				t.Fatalf("会话结束影响了连接: %v", got.err)
			}
		})
	}
}

func TestSessionMatchPanicEndsConnectionAndIsReported(t *testing.T) {
	var logs bytes.Buffer
	previousLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	defer slog.SetDefault(previousLogger)
	backend, url, ctx := newCallServer(t)
	observed := make(chan *moemoe.GroupAtMessage, 2)
	if err := backend.OnGroupAtMessage(func(_ context.Context, event *moemoe.GroupAtMessage) error {
		observed <- event
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	peer := dialCallPeer(t, ctx, url, "test-bot")
	writeEventFrame(t, ctx, peer, groupAtFrame)
	seed := receiveGroupAt(t, ctx, observed)
	session := captureSession(t, ctx, seed, "user", func(*moemoe.GroupAtMessage) bool { panic("test-match-panic") })
	writeEventFrame(t, ctx, peer, groupAtFrame)
	if _, err := session.Wait(ctx); !errors.Is(err, moemoe.ErrDisconnected) || !strings.Contains(err.Error(), "test-match-panic") {
		t.Fatalf("匹配失败未结束连接或丢失原因: %v", err)
	}
	if err := backend.Close(); err != nil {
		t.Fatal(err)
	}
	if strings.Count(logs.String(), `会话匹配回调 panic: test-match-panic`) != 1 || !strings.Contains(logs.String(), "goroutine") {
		t.Fatalf("匹配 panic 未在连接边界记录一次及堆栈: %s", logs.String())
	}
	if len(observed) != 0 {
		t.Fatal("匹配失败的事件不应当作未匹配继续分发")
	}
}

func captureSession(t *testing.T, ctx context.Context, event *moemoe.GroupAtMessage, scope string, match func(*moemoe.GroupAtMessage) bool) *moemoe.Session {
	t.Helper()
	session, err := event.Capture(ctx, scope, time.Second, match)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(session.Close)
	return session
}

func writeSessionMessage(t *testing.T, ctx context.Context, peer callPeer, message moemoe.GroupMessage) {
	t.Helper()
	if err := wsjson.Write(ctx, peer.ws, map[string]any{
		"type": "event", "app_id": "event-app",
		"payload": map[string]any{"id": "event-test", "s": 42, "t": "GROUP_AT_MESSAGE_CREATE", "d": message},
	}); err != nil {
		t.Fatal(err)
	}
}
