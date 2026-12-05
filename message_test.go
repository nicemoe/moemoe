package moemoe_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/coder/websocket/wsjson"

	"github.com/nicemoe/moemoe"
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
			if err := backend.OnGroupAtMessage(func(ctx context.Context, event *moemoe.MessageEvent) error {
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

// 场景选择及两个端点依据 Python Event.scene、Bot.deliver/upload 和 robot/PROTOCOL.md。
func TestRepliesRouteOrdinaryGroupAndPrivateMessages(t *testing.T) {
	for _, tc := range []struct {
		kind    string
		groupID string
		path    string
	}{
		{"GROUP_MESSAGE_CREATE", "group-test", "/v2/groups/group-test/"},
		{"C2C_MESSAGE_CREATE", "", "/v2/users/user-test/"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			backend, url, ctx := newCallServer(t)
			done := make(chan error, 1)
			received := make(chan *moemoe.MessageEvent, 1)
			if err := backend.OnMessage(func(ctx context.Context, event *moemoe.MessageEvent) (err error) {
				received <- event
				defer func() { done <- err }()
				if _, err := event.SendText(ctx, " 原样文本 "); err != nil {
					return err
				}
				if _, err := event.SendMarkdown(ctx, moemoe.Markdown{Content: "**原样 Markdown**"}); err != nil {
					return err
				}
				_, err = event.SendImage(ctx, imageURL)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			peer := dialCallPeer(t, ctx, url, "test-bot")
			writeMessage(t, ctx, peer, tc.kind, moemoe.MessageData{
				ID: "message-test", GroupOpenID: tc.groupID,
				Author: moemoe.MessageAuthor{UserOpenID: "user-test"},
			})
			event := receiveMessage(t, ctx, received)
			for _, want := range []struct {
				endpoint string
				body     string
				response string
			}{
				{"messages", `{"content":" 原样文本 ","msg_type":0,"msg_id":"message-test"}`, `{"id":"text"}`},
				{"messages", `{"msg_type":2,"markdown":{"content":"**原样 Markdown**"},"msg_id":"message-test"}`, `{"id":"markdown"}`},
				{"files", `{"file_type":1,"url":"` + imageURL + `","srv_send_msg":false}`, imageUploadBody},
				{"messages", `{"msg_type":7,"media":{"file_info":"opaque-test+/="},"msg_id":"message-test"}`, `{"id":"image"}`},
			} {
				call := peer.nextCall(t, ctx)
				var gotBody, wantBody any
				if err := json.Unmarshal(call.Body, &gotBody); err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal([]byte(want.body), &wantBody); err != nil {
					t.Fatal(err)
				}
				if call.Method != http.MethodPost || call.Path != tc.path+want.endpoint || !reflect.DeepEqual(gotBody, wantBody) {
					t.Fatalf("消息顺序、场景或正文错误: %+v body=%s", call, call.Body)
				}
				if (want.endpoint == "files" && call.Passive != nil) || (want.endpoint == "messages" && string(call.Passive) != `"auto"`) {
					t.Fatalf("被动凭据字段错误: %s", call.Passive)
				}
				peer.reply(t, ctx, call.Echo, 200, want.response, "")
			}
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-ctx.Done():
				t.Fatal("回复未完成")
			}
			dialCallPeer(t, ctx, url, "test-bot")
			if _, err := event.SendText(ctx, "旧事件"); !errors.Is(err, moemoe.ErrDisconnected) {
				t.Fatalf("重连后旧事件使用了新连接: %v", err)
			}
		})
	}
}

func TestMessageTextHelper(t *testing.T) {
	msg := moemoe.Message{
		moemoe.Text("前"), moemoe.At("U1"), moemoe.Image("https://x/1.png"),
		moemoe.Text("中"), moemoe.Markdown{Content: "**忽略**"}, moemoe.At("all"), moemoe.Text("后"),
	}
	if got := msg.Text(); got != "前中后" {
		t.Fatalf("Message.Text() = %q; want 前中后", got)
	}
	if got := (moemoe.Message{}).Text(); got != "" {
		t.Fatalf("empty Message.Text() = %q; want empty", got)
	}
}

func TestSendTextAndAtCombinations(t *testing.T) {
	for _, tc := range []struct {
		name        string
		kind        string
		groupID     string
		message     moemoe.Message
		wantPath    string
		wantContent string
		wantErr     string
	}{
		{
			name:        "empty message sends empty text",
			kind:        "GROUP_AT_MESSAGE_CREATE",
			groupID:     "group-test",
			message:     moemoe.Message{},
			wantPath:    "/v2/groups/group-test/messages",
			wantContent: "",
		},
		{
			name:        "multiple text and at in group",
			kind:        "GROUP_MESSAGE_CREATE",
			groupID:     "group-test",
			message:     moemoe.Message{moemoe.Text("你好 "), moemoe.At("U9"), moemoe.Text(" 和 "), moemoe.At("all"), moemoe.Text("！")},
			wantPath:    "/v2/groups/group-test/messages",
			wantContent: `你好 <qqbot-at-user id="U9" /> 和 <qqbot-at-everyone />！`,
		},
		{
			name:        "at user in private message",
			kind:        "C2C_MESSAGE_CREATE",
			groupID:     "",
			message:     moemoe.Message{moemoe.At("U9"), moemoe.Text(" 在吗")},
			wantPath:    "/v2/users/user-test/messages",
			wantContent: `<qqbot-at-user id="U9" /> 在吗`,
		},
		{
			name:    "at all rejected in private message before sending",
			kind:    "C2C_MESSAGE_CREATE",
			groupID: "",
			message: moemoe.Message{moemoe.Text("公告 "), moemoe.At("all")},
			wantErr: "私聊不支持 @ 全体成员",
		},
		{
			name:    "nil segment rejected before sending",
			kind:    "GROUP_AT_MESSAGE_CREATE",
			groupID: "group-test",
			message: moemoe.Message{moemoe.Text("hi"), nil},
			wantErr: "消息段不能为空",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend, url, ctx := newCallServer(t)
			type sendOutcome struct {
				results []moemoe.Result
				err     error
			}
			done := make(chan sendOutcome, 1)
			if err := backend.OnMessage(func(ctx context.Context, event *moemoe.MessageEvent) error {
				results, err := event.Send(ctx, tc.message)
				done <- sendOutcome{results: results, err: err}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			peer := dialCallPeer(t, ctx, url, "test-bot")
			writeMessage(t, ctx, peer, tc.kind, moemoe.MessageData{
				ID: "message-test", GroupOpenID: tc.groupID,
				Author: moemoe.MessageAuthor{UserOpenID: "user-test"},
			})

			if tc.wantErr != "" {
				select {
				case got := <-done:
					if got.err == nil || !strings.Contains(got.err.Error(), tc.wantErr) || len(got.results) != 0 {
						t.Fatalf("预期发送前报错 %q，实际: results=%+v err=%v", tc.wantErr, got.results, got.err)
					}
				case <-ctx.Done():
					t.Fatal("回调未完成")
				}
				if err := backend.Close(); err != nil {
					t.Fatal(err)
				}
				select {
				case call, ok := <-peer.calls:
					if ok {
						t.Fatalf("校验失败后仍发出调用: %+v", call)
					}
				case <-ctx.Done():
					t.Fatal("连接未关闭")
				}
				return
			}

			call := peer.nextCall(t, ctx)
			var body struct {
				Content string `json:"content"`
				MsgType int    `json:"msg_type"`
				MsgID   string `json:"msg_id"`
			}
			if err := json.Unmarshal(call.Body, &body); err != nil {
				t.Fatal(err)
			}
			if call.Method != http.MethodPost || call.Path != tc.wantPath || string(call.Passive) != `"auto"` ||
				body.MsgType != 0 || body.MsgID != "message-test" || body.Content != tc.wantContent {
				t.Fatalf("发送内容不符: call=%+v body=%+v wantContent=%q", call, body, tc.wantContent)
			}
			peer.reply(t, ctx, call.Echo, 200, `{"id":"sent-1"}`, `{"used":true,"seq":1}`)
			select {
			case got := <-done:
				if got.err != nil || len(got.results) != 1 || got.results[0].Status != 200 || string(got.results[0].Body) != `{"id":"sent-1"}` {
					t.Fatalf("回执不符: results=%+v err=%v", got.results, got.err)
				}
			case <-ctx.Done():
				t.Fatal("发送未完成")
			}
		})
	}
}

func TestSendImageAndMarkdownCombinations(t *testing.T) {
	type step struct {
		endpoint string
		body     string
		status   int
		response string
	}
	type sendOutcome struct {
		results []moemoe.Result
		err     error
	}

	for _, tc := range []struct {
		name        string
		kind        string
		groupID     string
		message     moemoe.Message
		pathPrefix  string
		steps       []step
		wantResults int
		wantErr     string
	}{
		{
			name:       "markdown absorbs text and merges verify flag",
			kind:       "GROUP_AT_MESSAGE_CREATE",
			groupID:    "group-test",
			pathPrefix: "/v2/groups/group-test/",
			message: moemoe.Message{
				moemoe.Markdown{Content: "## 标题"},
				moemoe.Text("正文"),
				moemoe.Markdown{Content: "结尾", ForceVerifyImageResource: true},
			},
			steps: []step{
				{"messages", `{"msg_type":2,"markdown":{"content":"## 标题正文结尾","force_verify_image_resource":true},"msg_id":"message-test"}`, 200, `{"id":"md-1"}`},
			},
			wantResults: 1,
		},
		{
			name:       "text interleaved with multiple images uploads all first then puts all text on first image",
			kind:       "GROUP_MESSAGE_CREATE",
			groupID:    "group-test",
			pathPrefix: "/v2/groups/group-test/",
			message: moemoe.Message{
				moemoe.Text("前"), moemoe.Image("https://x/a.png"),
				moemoe.Text("中"), moemoe.Image("https://x/b.png"), moemoe.Text("后"),
			},
			steps: []step{
				{"files", `{"file_type":1,"url":"https://x/a.png","srv_send_msg":false}`, 200, `{"file_info":"FILE1"}`},
				{"files", `{"file_type":1,"url":"https://x/b.png","srv_send_msg":false}`, 200, `{"file_info":"FILE2"}`},
				{"messages", `{"content":"前中后","msg_type":7,"media":{"file_info":"FILE1"},"msg_id":"message-test"}`, 200, `{"id":"img-1"}`},
				{"messages", `{"msg_type":7,"media":{"file_info":"FILE2"},"msg_id":"message-test"}`, 200, `{"id":"img-2"}`},
			},
			wantResults: 2,
		},
		{
			name:       "at all with text and image sends separate text message first",
			kind:       "GROUP_MESSAGE_CREATE",
			groupID:    "group-test",
			pathPrefix: "/v2/groups/group-test/",
			message:    moemoe.Message{moemoe.At("all"), moemoe.Text("集合"), moemoe.Image("https://x/a.png")},
			steps: []step{
				{"files", `{"file_type":1,"url":"https://x/a.png","srv_send_msg":false}`, 200, `{"file_info":"FILE1"}`},
				{"messages", `{"content":"<qqbot-at-everyone />集合","msg_type":0,"msg_id":"message-test"}`, 200, `{"id":"txt-1"}`},
				{"messages", `{"msg_type":7,"media":{"file_info":"FILE1"},"msg_id":"message-test"}`, 200, `{"id":"img-1"}`},
			},
			wantResults: 2,
		},
		{
			name:       "at all with markdown and image absorbs mention into markdown",
			kind:       "GROUP_MESSAGE_CREATE",
			groupID:    "group-test",
			pathPrefix: "/v2/groups/group-test/",
			message:    moemoe.Message{moemoe.At("all"), moemoe.Markdown{Content: "集合"}, moemoe.Image("https://x/a.png")},
			steps: []step{
				{"files", `{"file_type":1,"url":"https://x/a.png","srv_send_msg":false}`, 200, `{"file_info":"FILE1"}`},
				{"messages", `{"msg_type":2,"markdown":{"content":"<qqbot-at-everyone />集合"},"msg_id":"message-test"}`, 200, `{"id":"md-1"}`},
				{"messages", `{"msg_type":7,"media":{"file_info":"FILE1"},"msg_id":"message-test"}`, 200, `{"id":"img-1"}`},
			},
			wantResults: 2,
		},
		{
			name:       "private at all with image rejects before uploading",
			kind:       "C2C_MESSAGE_CREATE",
			groupID:    "",
			pathPrefix: "/v2/users/user-test/",
			message:    moemoe.Message{moemoe.Image("https://x/a.png"), moemoe.At("all")},
			wantErr:    "私聊不支持 @ 全体成员",
		},
		{
			name:       "second image upload failure aborts before sending any message",
			kind:       "GROUP_MESSAGE_CREATE",
			groupID:    "group-test",
			pathPrefix: "/v2/groups/group-test/",
			message:    moemoe.Message{moemoe.Text("看图"), moemoe.Image("https://x/a.png"), moemoe.Image("https://x/b.png")},
			steps: []step{
				{"files", `{"file_type":1,"url":"https://x/a.png","srv_send_msg":false}`, 200, `{"file_info":"FILE1"}`},
				{"files", `{"file_type":1,"url":"https://x/b.png","srv_send_msg":false}`, 400, `{"err_code":40034004,"message":"bad image"}`},
			},
			wantResults: 0,
			wantErr:     "40034004",
		},
		{
			name:       "mid-delivery send failure stops and returns already sent results",
			kind:       "GROUP_MESSAGE_CREATE",
			groupID:    "group-test",
			pathPrefix: "/v2/groups/group-test/",
			message:    moemoe.Message{moemoe.Markdown{Content: "# 标题"}, moemoe.Image("https://x/a.png"), moemoe.Image("https://x/b.png")},
			steps: []step{
				{"files", `{"file_type":1,"url":"https://x/a.png","srv_send_msg":false}`, 200, `{"file_info":"FILE1"}`},
				{"files", `{"file_type":1,"url":"https://x/b.png","srv_send_msg":false}`, 200, `{"file_info":"FILE2"}`},
				{"messages", `{"msg_type":2,"markdown":{"content":"# 标题"},"msg_id":"message-test"}`, 200, `{"id":"md-1"}`},
				{"messages", `{"msg_type":7,"media":{"file_info":"FILE1"},"msg_id":"message-test"}`, 403, `{"err_code":40034141,"message":"denied"}`},
			},
			wantResults: 1,
			wantErr:     "40034141",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend, url, ctx := newCallServer(t)
			done := make(chan sendOutcome, 1)
			if err := backend.OnMessage(func(ctx context.Context, event *moemoe.MessageEvent) error {
				results, err := event.Send(ctx, tc.message)
				done <- sendOutcome{results: results, err: err}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			peer := dialCallPeer(t, ctx, url, "test-bot")
			writeMessage(t, ctx, peer, tc.kind, moemoe.MessageData{
				ID: "message-test", GroupOpenID: tc.groupID,
				Author: moemoe.MessageAuthor{UserOpenID: "user-test"},
			})

			for i, want := range tc.steps {
				call := peer.nextCall(t, ctx)
				var gotBody, wantBody any
				if err := json.Unmarshal(call.Body, &gotBody); err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal([]byte(want.body), &wantBody); err != nil {
					t.Fatal(err)
				}
				if call.Method != http.MethodPost || call.Path != tc.pathPrefix+want.endpoint || !reflect.DeepEqual(gotBody, wantBody) {
					t.Fatalf("第 %d 步调用不符:\ngot:  %s %s %s\nwant: POST %s%s %s", i+1, call.Method, call.Path, call.Body, tc.pathPrefix, want.endpoint, want.body)
				}
				if (want.endpoint == "files" && call.Passive != nil) || (want.endpoint == "messages" && string(call.Passive) != `"auto"`) {
					t.Fatalf("第 %d 步 passive 不符: %s", i+1, call.Passive)
				}
				peer.reply(t, ctx, call.Echo, want.status, want.response, "")
			}

			select {
			case got := <-done:
				if len(got.results) != tc.wantResults {
					t.Fatalf("返回结果数 = %d; want %d (err=%v)", len(got.results), tc.wantResults, got.err)
				}
				if tc.wantErr != "" {
					if got.err == nil || !strings.Contains(got.err.Error(), tc.wantErr) {
						t.Fatalf("预期错误 %q，实际: %v", tc.wantErr, got.err)
					}
				} else if got.err != nil {
					t.Fatalf("意外错误: %v", got.err)
				}
			case <-ctx.Done():
				t.Fatal("发送未完成")
			}

			if err := backend.Close(); err != nil {
				t.Fatal(err)
			}
			select {
			case call, ok := <-peer.calls:
				if ok {
					t.Fatalf("发送结束或失败后仍产生多余调用: %+v", call)
				}
			case <-ctx.Done():
				t.Fatal("连接未关闭")
			}
		})
	}
}
