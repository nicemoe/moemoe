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
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/nicemoe/moemoe"
)

func TestSessionsMatchBeforeCommandsAndCallbacks(t *testing.T) {
	backend, url, ctx := newCallServer(t)
	observed := make(chan *moemoe.MessageEvent, 16)
	commandIDs := make(chan string, 8)
	if err := backend.OnGroupAtMessage(func(_ context.Context, event *moemoe.MessageEvent) error {
		observed <- event
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := backend.OnCommand("caught", func(_ context.Context, event *moemoe.MessageEvent, _ moemoe.CommandInput) error {
		commandIDs <- event.Data.ID
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	peer := dialCallPeer(t, ctx, url, "test-bot")
	other := dialCallPeer(t, ctx, url, "other-bot")
	writeEventFrame(t, ctx, peer, readyFrame)
	writeEventFrame(t, ctx, peer, groupAtFrame)
	seed := receiveMessage(t, ctx, observed)
	// scene 先注册，仍必须让 user 优先；同一 user 按注册顺序找首个匹配。
	scene := captureSession(t, ctx, seed, "scene", nil)
	rejected := captureSession(t, ctx, seed, "user", func(*moemoe.MessageEvent) bool { return false })
	match := func(event *moemoe.MessageEvent) bool { return strings.HasPrefix(event.Data.Content, "/caught") }
	first := captureSession(t, ctx, seed, "user", match)
	second := captureSession(t, ctx, seed, "user", match)
	for _, id := range []string{"first", "second"} {
		message := seed.Data
		message.ID, message.Content = id, "/caught 42"
		writeMessage(t, ctx, peer, "GROUP_AT_MESSAGE_CREATE", message)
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
	writeMessage(t, ctx, peer, "GROUP_AT_MESSAGE_CREATE", message)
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
	writeMessage(t, ctx, peer, "GROUP_AT_MESSAGE_CREATE", message)
	if got, err := scene.Wait(ctx); err != nil || got.Data.ID != "other-user" {
		t.Fatalf("其他用户未交给 scene: %+v, %v", got, err)
	}
	message = seed.Data
	message.ID, message.GroupOpenID, message.Content = "other-group", "other-group", "hello"
	writeMessage(t, ctx, peer, "GROUP_AT_MESSAGE_CREATE", message)
	if got := receiveMessage(t, ctx, observed); got.Data.ID != "other-group" {
		t.Fatalf("不同群被会话消费: %+v", got)
	}
	message = seed.Data
	message.ID, message.Content = "other-connection", "hello"
	writeMessage(t, ctx, other, "GROUP_AT_MESSAGE_CREATE", message)
	if got := receiveMessage(t, ctx, observed); got.Data.ID != "other-connection" || got.Bot.ID != "other-bot" {
		t.Fatalf("不同连接被会话消费: %+v", got)
	}
	scene.Close()
	second.Close()
	message.ID, message.Content = "unmatched", "/caught 44"
	writeMessage(t, ctx, peer, "GROUP_AT_MESSAGE_CREATE", message)
	if got := receiveMessage(t, ctx, observed); got.Data.ID != "unmatched" {
		t.Fatalf("匹配函数拒绝后未继续分发: %+v", got)
	}
	select {
	case id := <-commandIDs:
		if id != "unmatched" {
			t.Fatalf("会话已消费的消息仍进入命令: %q", id)
		}
	case <-ctx.Done():
		t.Fatal("未匹配消息未进入命令回调")
	}
	rejected.Close()
	if err := backend.Close(); err != nil {
		t.Fatal(err)
	}
	close(commandIDs)
	var extra []string
	for id := range commandIDs {
		extra = append(extra, id)
	}
	if len(extra) != 0 {
		t.Fatalf("会话已消费的消息仍进入命令: %q", extra)
	}
	if len(observed) != 0 {
		t.Fatal("会话已消费的消息仍进入普通回调")
	}
}

func TestSessionUsesMemberOpenIDWhenAuthorIDIsAbsent(t *testing.T) {
	backend, url, ctx := newCallServer(t)
	observed := make(chan *moemoe.MessageEvent, 4)
	if err := backend.OnGroupAtMessage(func(_ context.Context, event *moemoe.MessageEvent) error {
		observed <- event
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	peer := dialCallPeer(t, ctx, url, "test-bot")
	writeEventFrame(t, ctx, peer, strings.Replace(groupAtFrame, `"id":"sender-test",`, "", 1))
	seed := receiveMessage(t, ctx, observed)
	session := captureSession(t, ctx, seed, "user", nil)
	message := seed.Data
	message.ID, message.Author.MemberOpenID = "other-member", "other-member"
	writeMessage(t, ctx, peer, "GROUP_AT_MESSAGE_CREATE", message)
	if got := receiveMessage(t, ctx, observed); got.Data.ID != "other-member" {
		t.Fatal("不同 member_openid 被合并")
	}
	message.ID, message.Author.MemberOpenID = "same-member", "member-test"
	writeMessage(t, ctx, peer, "GROUP_AT_MESSAGE_CREATE", message)
	if got, err := session.Wait(ctx); err != nil || got.Data.ID != "same-member" {
		t.Fatalf("未按 member_openid 匹配: %+v, %v", got, err)
	}
}

func TestSessionsSeparateGroupAndPrivateScenes(t *testing.T) {
	for _, scope := range []string{"user", "scene"} {
		t.Run(scope, func(t *testing.T) {
			backend, url, ctx := newCallServer(t)
			observed := make(chan *moemoe.MessageEvent, 8)
			checked := make(chan struct{}, 8)
			if err := backend.OnMessage(func(_ context.Context, event *moemoe.MessageEvent) error {
				observed <- event
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			toMe := false
			if err := backend.RegisterCommand(moemoe.Command{
				Name: "blocked", ToMe: &toMe,
				Permission: func(*moemoe.MessageEvent, []string) bool { checked <- struct{}{}; return false },
				Handler: func(context.Context, *moemoe.MessageEvent, moemoe.CommandInput) error {
					return errors.New("unexpected command")
				},
			}); err != nil {
				t.Fatal(err)
			}
			peer := dialCallPeer(t, ctx, url, "test-bot")
			group := moemoe.MessageData{ID: "group-seed", GroupOpenID: "same-id", Author: moemoe.MessageAuthor{ID: "same-id"}}
			private := moemoe.MessageData{ID: "private-seed", Author: moemoe.MessageAuthor{UserOpenID: "same-id"}}
			writeMessage(t, ctx, peer, "GROUP_AT_MESSAGE_CREATE", group)
			groupSession := captureSession(t, ctx, receiveMessage(t, ctx, observed), "user", nil)
			writeMessage(t, ctx, peer, "C2C_MESSAGE_CREATE", private)
			privateSession := captureSession(t, ctx, receiveMessage(t, ctx, observed), scope, nil)
			// 群 @ 建立的会话接收同群普通消息；它不经过命令的 to_me 或权限检查。
			group.ID, group.Content = "ordinary-reply", "/blocked"
			writeMessage(t, ctx, peer, "GROUP_MESSAGE_CREATE", group)
			if event, err := groupSession.Wait(ctx); err != nil || event.Type != "GROUP_MESSAGE_CREATE" || event.Data.ID != group.ID {
				t.Fatalf("群会话未收到普通消息: %+v, %v", event, err)
			}
			private.ID, private.Content = "private-reply", "/blocked"
			writeMessage(t, ctx, peer, "C2C_MESSAGE_CREATE", private)
			if event, err := privateSession.Wait(ctx); err != nil || event.Type != "C2C_MESSAGE_CREATE" || event.Data.ID != private.ID {
				t.Fatalf("同标识的私聊与群聊混用会话: %+v, %v", event, err)
			}
			private.ID, private.Author.UserOpenID = "other-private", "other-user"
			writeMessage(t, ctx, peer, "C2C_MESSAGE_CREATE", private)
			if event := receiveMessage(t, ctx, observed); event.Data.ID != private.ID {
				t.Fatal("私聊 scene 合并了不同对方")
			}
			group.ID, group.Author.ID = "other-group-user", "other-user"
			writeMessage(t, ctx, peer, "GROUP_MESSAGE_CREATE", group)
			if event := receiveMessage(t, ctx, observed); event.Data.ID != group.ID {
				t.Fatal("群 user 会话合并了不同用户")
			}
			for range 2 {
				select {
				case <-checked:
				case <-ctx.Done():
					t.Fatal("会话未消费的消息没有执行命令权限检查")
				}
			}
			if err := backend.Close(); err != nil {
				t.Fatal(err)
			}
			if len(observed) != 0 || len(checked) != 0 {
				t.Fatal("会话消费的消息仍进入了普通回调或权限检查")
			}
			for _, session := range []*moemoe.Session{groupSession, privateSession} {
				if _, err := session.Wait(ctx); !errors.Is(err, moemoe.ErrDisconnected) {
					t.Fatalf("服务关闭未结束消息会话: %v", err)
				}
			}
		})
	}
}

func TestSessionEndsWithConnection(t *testing.T) {
	for _, action := range []string{"disconnect", "replace", "shutdown"} {
		t.Run(action, func(t *testing.T) {
			backend, url, ctx := newCallServer(t)
			observed := make(chan *moemoe.MessageEvent, 2)
			if err := backend.OnGroupAtMessage(func(_ context.Context, event *moemoe.MessageEvent) error {
				observed <- event
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			peer := dialCallPeer(t, ctx, url, "test-bot")
			writeEventFrame(t, ctx, peer, groupAtFrame)
			seed := receiveMessage(t, ctx, observed)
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
				fresh := receiveMessage(t, ctx, observed)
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
	if err := backend.OnCommand("ping", func(owner context.Context, event *moemoe.MessageEvent, _ moemoe.CommandInput) error {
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
	observed := make(chan *moemoe.MessageEvent, 8)
	type outcome struct {
		event *moemoe.MessageEvent
		err   error
	}
	completed := make(chan outcome, 1)
	if err := backend.OnCommand("ask", func(owner context.Context, event *moemoe.MessageEvent, _ moemoe.CommandInput) error {
		reply, err := event.PromptText(owner, "请回复确认", "user", 15*time.Millisecond,
			func(reply *moemoe.MessageEvent) bool { return reply.Data.Content == "确认" })
		completed <- outcome{reply, err}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := backend.OnGroupAtMessage(func(_ context.Context, event *moemoe.MessageEvent) error {
		observed <- event
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	peer := dialCallPeer(t, ctx, url, "test-bot")
	writeEventFrame(t, ctx, peer, readyFrame)
	writeEventFrame(t, ctx, peer, strings.Replace(groupAtFrame, "/ping", "/ask", 1))
	seed := receiveMessage(t, ctx, observed)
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
	writeMessage(t, ctx, peer, "GROUP_AT_MESSAGE_CREATE", message)
	if got := receiveMessage(t, ctx, observed); got.Data.ID != "unmatched" {
		t.Fatalf("筛选未通过的消息未继续分发: %+v", got)
	}
	message.ID, message.Content = "early-reply", "确认"
	writeMessage(t, ctx, peer, "GROUP_AT_MESSAGE_CREATE", message)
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
			observed := make(chan *moemoe.MessageEvent, 4)
			done := make(chan error, 1)
			cancelPrompt := make(chan context.CancelFunc, 1)
			if err := backend.OnCommand("ask", func(owner context.Context, event *moemoe.MessageEvent, _ moemoe.CommandInput) error {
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
			if err := backend.OnGroupAtMessage(func(_ context.Context, event *moemoe.MessageEvent) error {
				observed <- event
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			peer := dialCallPeer(t, ctx, url, "test-bot")
			writeEventFrame(t, ctx, peer, readyFrame)
			writeEventFrame(t, ctx, peer, strings.Replace(groupAtFrame, "/ping", "/ask", 1))
			seed := receiveMessage(t, ctx, observed)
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
			writeMessage(t, ctx, peer, "GROUP_AT_MESSAGE_CREATE", message)
			if got := receiveMessage(t, ctx, observed); got.Data.ID != "after-prompt" {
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

func TestSessionMatchPanicClosesSessionAndKeepsConnection(t *testing.T) {
	var logs bytes.Buffer
	previousLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	defer slog.SetDefault(previousLogger)
	backend, url, ctx := newCallServer(t)
	observed := make(chan *moemoe.MessageEvent, 4)
	if err := backend.OnGroupAtMessage(func(_ context.Context, event *moemoe.MessageEvent) error {
		observed <- event
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	peer := dialCallPeer(t, ctx, url, "test-bot")
	writeEventFrame(t, ctx, peer, groupAtFrame)
	seed := receiveMessage(t, ctx, observed)
	session := captureSession(t, ctx, seed, "user", func(*moemoe.MessageEvent) bool { panic("test-match-panic") })
	writeEventFrame(t, ctx, peer, groupAtFrame)
	if _, err := session.Wait(ctx); !errors.Is(err, moemoe.ErrSessionClosed) {
		t.Fatalf("匹配 panic 未关闭异常会话: %v", err)
	}
	// 连接和后续消息、调用必须保持可用，且已关闭的异常会话不再触发 panic。
	next := seed.Data
	next.ID, next.Content = "after-panic", "hello"
	writeMessage(t, ctx, peer, "GROUP_AT_MESSAGE_CREATE", next)
	if got := receiveMessage(t, ctx, observed); got.Data.ID != "after-panic" {
		t.Fatalf("匹配 panic 后连接未继续分发后续消息: %+v", got)
	}
	pending := startCall(ctx, backend, "test-bot", moemoe.Call{Method: http.MethodGet, Path: "/robot/status"})
	call := peer.nextCall(t, ctx)
	peer.reply(t, ctx, call.Echo, 200, `{"version":"ok"}`, "")
	if got := awaitCall(t, ctx, pending); got.err != nil {
		t.Fatalf("匹配 panic 后连接不可调用: %v", got.err)
	}
	if err := backend.Close(); err != nil {
		t.Fatal(err)
	}
	output := logs.String()
	if strings.Count(output, "Session match ") != 1 ||
		strings.Count(output, "panicked: test-match-panic") != 1 ||
		!strings.Contains(output, "goroutine ") {
		t.Fatalf("匹配 panic 未记录一次错误及堆栈: %s", output)
	}
	if len(observed) != 0 {
		t.Fatal("触发匹配 panic 的事件不应当作未匹配继续分发")
	}
}

func captureSession(t *testing.T, ctx context.Context, event *moemoe.MessageEvent, scope string, match func(*moemoe.MessageEvent) bool) *moemoe.Session {
	t.Helper()
	session, err := event.Capture(ctx, scope, time.Second, match)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(session.Close)
	return session
}

func writeMessage(t *testing.T, ctx context.Context, peer callPeer, kind string, message moemoe.MessageData) {
	t.Helper()
	if err := wsjson.Write(ctx, peer.ws, map[string]any{
		"type": "event", "app_id": "event-app",
		"payload": map[string]any{"id": "event-test", "s": 42, "t": kind, "d": message},
	}); err != nil {
		t.Fatal(err)
	}
}
