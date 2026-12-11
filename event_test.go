package moemoe_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/nicemoe/moemoe"
)

// 字段来自 robot 的 PROTOCOL.md、wire/frame_test.go、main.go 和 moemoe 的事件样本，标识均为测试值。
const groupAtPayload = `{"id":"event-test","op":0,"s":42,"t":"GROUP_AT_MESSAGE_CREATE","d":{"id":"message-test","group_openid":"group-test","content":" <@bot-openid> /ping ","author":{"id":"sender-test","member_openid":"member-test","nickname":"个人昵称","member_nickname":"群名片"},"nullable":null,"zero":0},"new_field":9007199254740993}`

const groupAtFrame = `{"type":"event","app_id":"event-app","payload":` + groupAtPayload + `}`

const readyFrame = `{"type":"robot","event":"ready","data":{"bot":"test-bot","app_id":"ready-app","name":"测试机器人","gateway_id":"gateway-test","openid":"bot-openid","version":"test"}}`

func TestGroupAtMessageKeepsPayloadAndCallsOnReceivingConnection(t *testing.T) {
	backend, url, ctx := newCallServer(t)
	received := make(chan *moemoe.MessageEvent, 2)
	completed := make(chan callResult, 1)
	if err := backend.OnGroupAtMessage(func(ctx context.Context, event *moemoe.MessageEvent) error {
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

	first := receiveMessage(t, ctx, received)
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
	second := receiveMessage(t, ctx, received)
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
	received := make(chan *moemoe.MessageEvent, 2)
	if err := backend.OnGroupAtMessage(func(_ context.Context, event *moemoe.MessageEvent) error {
		received <- event
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	peer := dialCallPeer(t, ctx, url, "test-bot")
	frame := strings.Replace(groupAtFrame, `"s":42,`, "", 1)
	frame = strings.Replace(frame, `"id":"sender-test",`, "", 1)
	writeEventFrame(t, ctx, peer, frame)
	event := receiveMessage(t, ctx, received)
	if event.Bot.ID != "test-bot" || event.Bot.AppID != "event-app" ||
		event.Bot.Ready != nil || event.Bot.OpenID != "" || event.Seq != nil ||
		event.Data.Author.ID != "" || event.Data.Author.MemberOpenID != "member-test" {
		t.Fatalf("ready 之前的身份或缺失字段不符: %+v", event)
	}

	writeEventFrame(t, ctx, peer, readyFrame)
	writeEventFrame(t, ctx, peer, groupAtFrame)
	after := receiveMessage(t, ctx, received)
	if after.Bot.OpenID != "bot-openid" || event.Bot.OpenID != "" || event.Bot.Ready != nil {
		t.Fatal("状态更新应体现在后续事件的身份快照中")
	}
}

func TestGroupAtCallbackEndsWithItsConnection(t *testing.T) {
	for _, action := range []string{"disconnect", "replace", "shutdown"} {
		t.Run(action, func(t *testing.T) {
			backend, url, ctx := newCallServer(t)
			type runningEvent struct {
				event *moemoe.MessageEvent
				ctx   context.Context
			}
			started := make(chan runningEvent, 1)
			canceled := make(chan error, 1)
			finished := make(chan struct{})
			release := make(chan struct{}, 1)
			defer close(release)
			if err := backend.OnGroupAtMessage(func(callbackCtx context.Context, event *moemoe.MessageEvent) error {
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
		{"ordinary group without group ID", `{"type":"event","app_id":"test-app","payload":{"t":"GROUP_MESSAGE_CREATE","d":{"id":"message-test","author":{"id":"sender-test"}}}}`, "group_openid"},
		{"private without author", `{"type":"event","app_id":"test-app","payload":{"t":"C2C_MESSAGE_CREATE","d":{"id":"message-test"}}}`, "发送者"},
		{"private without ID", `{"type":"event","app_id":"test-app","payload":{"t":"C2C_MESSAGE_CREATE","d":{"author":{"user_openid":"sender-test"}}}}`, "id"},
		{"invalid user openid", `{"type":"event","app_id":"test-app","payload":{"t":"C2C_MESSAGE_CREATE","d":{"id":"message-test","author":{"user_openid":123}}}}`, "user_openid"},
		{"invalid member role", strings.Replace(groupAtFrame, `"member_openid":"member-test"`, `"member_role":123,"member_openid":"member-test"`, 1), "member_role"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend, url, ctx := newCallServer(t)
			received := make(chan *moemoe.MessageEvent, 1)
			if err := backend.OnMessage(func(_ context.Context, event *moemoe.MessageEvent) error {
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
	for _, handler := range []func(context.Context, *moemoe.MessageEvent) error{
		func(context.Context, *moemoe.MessageEvent) error {
			called <- struct{}{}
			return errors.New("test-handler-error")
		},
		func(context.Context, *moemoe.MessageEvent) error {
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
	if strings.Count(output, "handler failed: test-handler-error") != 1 ||
		strings.Count(output, "handler panicked: test-handler-panic") != 1 ||
		!strings.Contains(output, "goroutine ") {
		t.Fatalf("回调失败未各记录一次错误及 panic 堆栈: %s", output)
	}
	// 验证错误/panic 日志中的 message_id 与消息接收日志使用的 8 位转换后 ID 一致，不输出原始长 ID。
	var recvID string
	var matchedFail, matchedPanic bool
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		var entry struct {
			Msg string `json:"msg"`
		}
		if json.Unmarshal([]byte(line), &entry) != nil {
			continue
		}
		if idx := strings.Index(entry.Msg, "Message "); idx >= 0 {
			fields := strings.Fields(entry.Msg[idx+len("Message "):])
			if len(fields) > 0 {
				if strings.Contains(entry.Msg, "handler failed:") {
					matchedFail = true
					if len(fields[0]) != 8 || fields[0] != recvID {
						t.Fatalf("错误日志摘要 %q 与接收日志摘要 %q 不一致:\n%s", fields[0], recvID, output)
					}
				} else if strings.Contains(entry.Msg, "handler panicked:") {
					matchedPanic = true
					if len(fields[0]) != 8 || fields[0] != recvID {
						t.Fatalf("panic 日志摘要 %q 与接收日志摘要 %q 不一致:\n%s", fields[0], recvID, output)
					}
				} else if recvID == "" {
					recvID = fields[0]
				}
			}
		}
	}
	if len(recvID) != 8 || !matchedFail || !matchedPanic {
		t.Fatalf("未在日志中解析到一致的 8 位消息摘要 ID (recv=%q fail=%v panic=%v):\n%s", recvID, matchedFail, matchedPanic, output)
	}
}

func TestQuotedAndAttachmentsReadFromEvent(t *testing.T) {
	backend, url, ctx := newCallServer(t)
	received := make(chan *moemoe.MessageEvent, 4)
	if err := backend.OnMessage(func(_ context.Context, event *moemoe.MessageEvent) error {
		received <- event
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	peer := dialCallPeer(t, ctx, url, "test-bot")

	// 1. 携带 message_scene.ext、msg_elements 与 attachments 的引用消息。
	quotedFrame := `{"type":"event","app_id":"event-app","payload":{"id":"ev-q1","t":"GROUP_AT_MESSAGE_CREATE","d":{"id":"msg-q1","group_openid":"group-test","content":"/识别","author":{"member_openid":"sender-test"},"attachments":[{"url":"multimedia.nt.qq.com.cn/cur.png","content_type":"image/png","filename":"cur.png"}],"message_scene":{"ext":["msg_idx=REFIDX_cur","ref_msg_idx=REFIDX_target"]},"msg_elements":[{"msg_idx":"REFIDX_other","content":"不该选中"},{"msg_idx":"REFIDX_target","content":"原来那句","attachments":[{"url":"https://img.example.com/q.jpg","content_type":"image/jpeg"}]}]}}}`
	writeEventFrame(t, ctx, peer, quotedFrame)
	ev := receiveMessage(t, ctx, received)
	if ev.MsgIdx() != "REFIDX_cur" || ev.RefMsgIdx() != "REFIDX_target" {
		t.Fatalf("引用索引提取不符: msg=%q ref=%q", ev.MsgIdx(), ev.RefMsgIdx())
	}
	if len(ev.Data.Attachments) != 1 || ev.Data.Attachments[0].URL != "multimedia.nt.qq.com.cn/cur.png" || ev.Data.Attachments[0].ContentType != "image/png" {
		t.Fatalf("当前消息附件不符: %+v", ev.Data.Attachments)
	}
	quoted := ev.Quoted()
	if quoted == nil {
		t.Fatal("未读取到被引用消息")
	}
	var qObj struct {
		Content     string                     `json:"content"`
		Attachments []moemoe.MessageAttachment `json:"attachments"`
	}
	if err := json.Unmarshal(quoted, &qObj); err != nil {
		t.Fatal(err)
	}
	if qObj.Content != "原来那句" || len(qObj.Attachments) != 1 || qObj.Attachments[0].URL != "https://img.example.com/q.jpg" {
		t.Fatalf("被引用消息原文不符: %s", quoted)
	}
	// 修改返回的副本不影响后续读取。
	quoted[0] = 'X'
	if fresh := ev.Quoted(); len(fresh) == 0 || fresh[0] != '{' {
		t.Fatalf("Quoted 未返回独立副本: %s", fresh)
	}

	// 2. ref_msg_idx 未命中 msg_elements 时返回 nil，不误选其它条目。
	unmatchedFrame := `{"type":"event","app_id":"event-app","payload":{"id":"ev-q2","t":"GROUP_AT_MESSAGE_CREATE","d":{"id":"msg-q2","group_openid":"group-test","content":"/识别","author":{"member_openid":"sender-test"},"message_scene":{"ext":["ref_msg_idx=REFIDX_missing"]},"msg_elements":[{"msg_idx":"REFIDX_other","content":"别的"}]}}}`
	writeEventFrame(t, ctx, peer, unmatchedFrame)
	ev2 := receiveMessage(t, ctx, received)
	if ev2.Quoted() != nil {
		t.Fatalf("未命中索引时 Quoted 应为 nil: %s", ev2.Quoted())
	}

	// 3. 无 message_scene 时返回空索引与 nil。
	writeEventFrame(t, ctx, peer, groupAtFrame)
	ev3 := receiveMessage(t, ctx, received)
	if ev3.MsgIdx() != "" || ev3.RefMsgIdx() != "" || ev3.Quoted() != nil {
		t.Fatalf("无引用场景应返回空值: msg=%q ref=%q quoted=%s", ev3.MsgIdx(), ev3.RefMsgIdx(), ev3.Quoted())
	}
}

func TestGroupMessageMentionsIsYouBeforeReady(t *testing.T) {
	backend, url, ctx := newCallServer(t)
	if err := backend.SetCommandMatching([]string{""}, nil); err != nil {
		t.Fatal(err)
	}
	matched := make(chan string, 2)
	if err := backend.OnCommand("绑定区服", func(_ context.Context, event *moemoe.MessageEvent, input moemoe.CommandInput) error {
		if !event.ToMe() {
			t.Error("mentions.is_you=true 时 ToMe 应为 true")
		}
		matched <- input.Raw
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	received := make(chan *moemoe.MessageEvent, 2)
	if err := backend.OnMessage(func(_ context.Context, event *moemoe.MessageEvent) error {
		received <- event
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	peer := dialCallPeer(t, ctx, url, "test-bot")
	// 故意不发带 openid 的 ready 帧，模拟首次启动 Bot.OpenID 为空。
	writeEventFrame(t, ctx, peer, `{"type":"robot","event":"ready","data":{"bot":"test-bot","app_id":"ready-app","name":"萌萌","openid":""}}`)

	// 1. mentions 中 is_you=true 且同时 @ 了其他人：只剥离机器人自身提及并正确匹配命令。
	selfMentionFrame := `{"type":"event","app_id":"event-app","payload":{"id":"ev-m1","t":"GROUP_MESSAGE_CREATE","d":{"id":"msg-m1","group_openid":"group-test","content":"<@F88351C19531DC0E23E3EA465C41F37A> 绑定区服 幽月轮 <@OTHER123>","author":{"member_openid":"sender-test"},"mentions":[{"id":"F88351C19531DC0E23E3EA465C41F37A","member_openid":"F88351C19531DC0E23E3EA465C41F37A","is_you":true,"bot":true,"username":"萌萌"},{"id":"OTHER123","member_openid":"OTHER123","is_you":false}]}}}`
	writeEventFrame(t, ctx, peer, selfMentionFrame)
	ev1 := receiveMessage(t, ctx, received)
	if !ev1.ToMe() || ev1.Text() != "绑定区服 幽月轮 <@OTHER123>" {
		t.Fatalf("is_you=true 处理异常: toMe=%v text=%q", ev1.ToMe(), ev1.Text())
	}
	select {
	case args := <-matched:
		if args != "幽月轮 <@OTHER123>" {
			t.Fatalf("命令参数不符: %q", args)
		}
	case <-ctx.Done():
		t.Fatal("未触发命令")
	}

	// 2. 只 @ 了其他人（is_you=false）：ToMe 必须为 false，且不得剥离他人的 @。
	otherMentionFrame := `{"type":"event","app_id":"event-app","payload":{"id":"ev-m2","t":"GROUP_MESSAGE_CREATE","d":{"id":"msg-m2","group_openid":"group-test","content":"<@OTHER123> 绑定区服 幽月轮","author":{"member_openid":"sender-test"},"mentions":[{"id":"OTHER123","member_openid":"OTHER123","is_you":false}]}}}`
	writeEventFrame(t, ctx, peer, otherMentionFrame)
	ev2 := receiveMessage(t, ctx, received)
	if ev2.ToMe() || ev2.Text() != "<@OTHER123> 绑定区服 幽月轮" {
		t.Fatalf("is_you=false 不应误判或剥离: toMe=%v text=%q", ev2.ToMe(), ev2.Text())
	}

	// 3. @全体成员（scope="all" 且 is_you=true）：不算直接提及机器人，ToMe 必须为 false 且不触发命令。
	allMentionFrame := `{"type":"event","app_id":"event-app","payload":{"id":"ev-m3","t":"GROUP_MESSAGE_CREATE","d":{"id":"msg-m3","group_openid":"group-test","content":"<@all>  测试全体原始消息","author":{"member_openid":"sender-test"},"mentions":[{"is_you":true,"scope":"all","username":"全体成员"}]}}}`
	writeEventFrame(t, ctx, peer, allMentionFrame)
	ev3 := receiveMessage(t, ctx, received)
	if ev3.ToMe() || ev3.Text() != "<@all>  测试全体原始消息" {
		t.Fatalf("@全体成员 不应判为 ToMe 或修改正文: toMe=%v text=%q", ev3.ToMe(), ev3.Text())
	}

	// 4. 同时 @全体成员 与 @机器人（scope="all" 排在前面）：仍应识别机器人自身并剥离机器人提及。
	allAndSelfFrame := `{"type":"event","app_id":"event-app","payload":{"id":"ev-m4","t":"GROUP_MESSAGE_CREATE","d":{"id":"msg-m4","group_openid":"group-test","content":"<@F88351C19531DC0E23E3EA465C41F37A> 绑定区服 <@all>","author":{"member_openid":"sender-test"},"mentions":[{"is_you":true,"scope":"all","username":"全体成员"},{"id":"F88351C19531DC0E23E3EA465C41F37A","member_openid":"F88351C19531DC0E23E3EA465C41F37A","is_you":true,"bot":true,"username":"萌萌"}]}}}`
	writeEventFrame(t, ctx, peer, allAndSelfFrame)
	ev4 := receiveMessage(t, ctx, received)
	if !ev4.ToMe() || ev4.Text() != "绑定区服 <@all>" {
		t.Fatalf("同时 @全体成员 与 @机器人 处理异常: toMe=%v text=%q", ev4.ToMe(), ev4.Text())
	}
	select {
	case args := <-matched:
		if args != "<@all>" {
			t.Fatalf("同时 @全体成员 与 @机器人 时命令参数不符: %q", args)
		}
	case <-ctx.Done():
		t.Fatal("等待同时 @全体成员 与 @机器人 命令超时")
	}
}

func TestAllowBotMessages(t *testing.T) {
	botFrame := `{"type":"event","app_id":"102134274","payload":{"id":"ev-bot-1","op":0,"s":3,"t":"GROUP_MESSAGE_CREATE","d":{"id":"msg-bot-1","group_openid":"group-test","group_name":"测试群","content":"/ping bot","author":{"id":"bot-author","member_openid":"bot-author","nickname":"萌萌","member_nickname":"萌萌","member_role":"member","bot":true}}}}`
	humanFrame := `{"type":"event","app_id":"102134274","payload":{"id":"ev-human-1","op":0,"s":4,"t":"GROUP_MESSAGE_CREATE","d":{"id":"msg-human-1","group_openid":"group-test","group_name":"测试群","content":"/ping human","author":{"id":"human-author","member_openid":"human-author","nickname":"真人","member_nickname":"真人","member_role":"member","bot":false}}}}`

	t.Run("default allows bot messages", func(t *testing.T) {
		backend, url, ctx := newCallServer(t)
		if err := backend.SetCommandToMe(false); err != nil {
			t.Fatal(err)
		}
		received := make(chan *moemoe.MessageEvent, 2)
		if err := backend.OnMessage(func(_ context.Context, event *moemoe.MessageEvent) error {
			received <- event
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		cmdArgs := make(chan string, 2)
		if err := backend.OnCommand("ping", func(_ context.Context, _ *moemoe.MessageEvent, input moemoe.CommandInput) error {
			cmdArgs <- input.Raw
			return nil
		}); err != nil {
			t.Fatal(err)
		}

		peer := dialCallPeer(t, ctx, url, "test-bot")
		writeEventFrame(t, ctx, peer, botFrame)

		ev := receiveMessage(t, ctx, received)
		if !ev.IsBot() || !ev.Data.Author.Bot {
			t.Fatalf("author.bot=true 未正确解析: isBot=%v author=%+v", ev.IsBot(), ev.Data.Author)
		}
		select {
		case got := <-cmdArgs:
			if got != "bot" {
				t.Fatalf("命令参数 = %q; want bot", got)
			}
		case <-ctx.Done():
			t.Fatal("默认模式未执行机器人消息触发的命令")
		}
	})

	t.Run("disabled keeps log and skips session, command and handlers", func(t *testing.T) {
		var logBuf bytes.Buffer
		prev := slog.Default()
		slog.SetDefault(slog.New(moemoe.NewLogHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelInfo})))
		t.Cleanup(func() { slog.SetDefault(prev) })

		backend, url, ctx := newCallServer(t)
		if err := backend.SetCommandToMe(false); err != nil {
			t.Fatal(err)
		}
		if err := backend.SetAllowBotMessages(false); err != nil {
			t.Fatal(err)
		}
		received := make(chan *moemoe.MessageEvent, 4)
		if err := backend.OnMessage(func(_ context.Context, event *moemoe.MessageEvent) error {
			received <- event
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		cmdArgs := make(chan string, 4)
		sessionGot := make(chan string, 2)
		sessionReady := make(chan struct{})
		if err := backend.OnCommand("start", func(cmdCtx context.Context, event *moemoe.MessageEvent, _ moemoe.CommandInput) error {
			session, err := event.Capture(cmdCtx, "scene", 5*time.Second, nil)
			if err != nil {
				return err
			}
			defer session.Close()
			close(sessionReady)
			reply, err := session.Wait(cmdCtx)
			if err != nil {
				return err
			}
			sessionGot <- reply.Data.Content
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if err := backend.OnCommand("ping", func(_ context.Context, _ *moemoe.MessageEvent, input moemoe.CommandInput) error {
			cmdArgs <- input.Raw
			return nil
		}); err != nil {
			t.Fatal(err)
		}

		peer := dialCallPeer(t, ctx, url, "test-bot")
		// 先用真人消息开启群会话。
		startFrame := `{"type":"event","app_id":"102134274","payload":{"id":"ev-start","t":"GROUP_MESSAGE_CREATE","d":{"id":"msg-start","group_openid":"group-test","content":"/start","author":{"id":"human-author","member_openid":"human-author"}}}}`
		writeEventFrame(t, ctx, peer, startFrame)
		_ = receiveMessage(t, ctx, received)
		select {
		case <-sessionReady:
		case <-ctx.Done():
			t.Fatal("群会话未开启")
		}

		// 发送机器人消息：应保留收到消息日志，但不消耗会话、不触发命令、不触发 OnMessage。
		writeEventFrame(t, ctx, peer, botFrame)
		select {
		case ev := <-received:
			t.Fatalf("禁用机器人消息后仍触发 OnMessage: %+v", ev)
		case got := <-cmdArgs:
			t.Fatalf("禁用机器人消息后仍触发命令: %q", got)
		case got := <-sessionGot:
			t.Fatalf("禁用机器人消息后仍被会话消耗: %q", got)
		case <-time.After(100 * time.Millisecond):
		}

		// 随后发送真人消息：先被群会话正常接收；再发一条真人命令应正常触发 OnMessage 与命令。
		writeEventFrame(t, ctx, peer, humanFrame)
		select {
		case got := <-sessionGot:
			if got != "/ping human" {
				t.Fatalf("会话收到内容 = %q; want /ping human", got)
			}
		case <-ctx.Done():
			t.Fatal("真人消息未被群会话接收")
		}

		humanFrame2 := strings.Replace(humanFrame, "msg-human-1", "msg-human-2", 1)
		writeEventFrame(t, ctx, peer, humanFrame2)
		ev := receiveMessage(t, ctx, received)
		if ev.IsBot() {
			t.Fatal("真人消息 IsBot 应为 false")
		}
		select {
		case got := <-cmdArgs:
			if got != "human" {
				t.Fatalf("真人命令参数 = %q; want human", got)
			}
		case <-ctx.Done():
			t.Fatal("真人命令未触发")
		}

		if !strings.Contains(logBuf.String(), "/ping bot") {
			t.Fatalf("忽略机器人消息时未保留收消息日志: %s", logBuf.String())
		}
	})

	t.Run("closed server returns ErrClosed", func(t *testing.T) {
		backend := moemoe.NewServer("")
		if err := backend.Close(); err != nil {
			t.Fatal(err)
		}
		if err := backend.SetAllowBotMessages(false); !errors.Is(err, net.ErrClosed) {
			t.Fatalf("已关闭服务应返回 net.ErrClosed: %v", err)
		}
	})
}

func TestUnionOpenIDParsing(t *testing.T) {
	backend, url, ctx := newCallServer(t)
	received := make(chan *moemoe.MessageEvent, 2)
	if err := backend.OnMessage(func(_ context.Context, event *moemoe.MessageEvent) error {
		received <- event
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	peer := dialCallPeer(t, ctx, url, "test-bot")

	withUnion := `{"type":"event","app_id":"app-union","payload":{"op":0,"s":4,"t":"GROUP_MESSAGE_CREATE","id":"ev-u1","d":{"id":"msg-u1","group_openid":"C811BEFE058CE191CB54498E5EA7E25C","union_group_openid":"CD5C30DA82E889A8D1767B7180F27893","content":"哈哈哈","author":{"id":"5AC00C039E3A694A6131AE19824478ED","member_openid":"5AC00C039E3A694A6131AE19824478ED","union_openid":"33D80BFDA8410FDABF2A8E4DC0A69CF1","member_nickname":"神奇","member_role":"owner","bot":false},"mentions":[{"id":"M1","member_openid":"M1","union_openid":"UM1","username":"路人"}]}}}`
	writeEventFrame(t, ctx, peer, withUnion)
	ev1 := receiveMessage(t, ctx, received)
	if ev1.Data.GroupOpenID != "C811BEFE058CE191CB54498E5EA7E25C" ||
		ev1.UnionGroupOpenID() != "CD5C30DA82E889A8D1767B7180F27893" ||
		ev1.UserOpenID() != "5AC00C039E3A694A6131AE19824478ED" ||
		ev1.UnionOpenID() != "33D80BFDA8410FDABF2A8E4DC0A69CF1" ||
		len(ev1.Data.Mentions) != 1 || ev1.Data.Mentions[0].UnionOpenID != "UM1" {
		t.Fatalf("union 字段解析不符: data=%+v", ev1.Data)
	}

	withoutUnion := `{"type":"event","app_id":"app-legacy","payload":{"op":0,"s":5,"t":"GROUP_MESSAGE_CREATE","id":"ev-u2","d":{"id":"msg-u2","group_openid":"G2","content":"旧机器人","author":{"id":"U2","member_openid":"U2","member_role":"member"}}}}`
	writeEventFrame(t, ctx, peer, withoutUnion)
	ev2 := receiveMessage(t, ctx, received)
	if ev2.Data.GroupOpenID != "G2" || ev2.UserOpenID() != "U2" ||
		ev2.UnionGroupOpenID() != "" || ev2.UnionOpenID() != "" {
		t.Fatalf("无 union 字段事件不应回退或错填: data=%+v", ev2.Data)
	}
}

func writeEventFrame(t *testing.T, ctx context.Context, peer callPeer, frame string) {
	t.Helper()
	if err := peer.ws.Write(ctx, websocket.MessageText, []byte(frame)); err != nil {
		t.Fatal(err)
	}
}

func receiveMessage(t *testing.T, ctx context.Context, received <-chan *moemoe.MessageEvent) *moemoe.MessageEvent {
	t.Helper()
	select {
	case event := <-received:
		return event
	case <-ctx.Done():
		t.Fatal("未收到消息回调")
		return nil
	}
}
