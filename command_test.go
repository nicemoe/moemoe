package moemoe_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"moemoe"
)

func TestCommandArgumentsAndTextReply(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
		reply   string
		errText string
	}{
		{"integer", " <@bot-openid> /number 42 ", "42", ""},
		{"extra argument", "/number -7 ignored", "-7", ""},
		{"quoted integer", `/number "42" ignored`, "42", ""},
		{"single quoted integer", "/number '-7'", "-7", ""},
		{"missing argument", "/number", "", "缺少整数参数"},
		{"invalid integer", "/number nope", "", "整数参数格式错误"},
		{"empty integer", `/number ""`, "", "整数参数格式错误"},
		{"unclosed quote", `/number "42`, "", "参数引号未闭合"},
		{"incomplete escape", `/number 42\`, "", "参数末尾缺少转义字符"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			previousLogger := slog.Default()
			slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
			defer slog.SetDefault(previousLogger)

			backend, url, ctx := newCallServer(t)
			completed := make(chan callResult, 1)
			if err := backend.OnCommand("number", func(ctx context.Context, event *moemoe.MessageEvent, input moemoe.CommandInput) (err error) {
				var result moemoe.Result
				defer func() { completed <- callResult{result: result, err: err} }()
				args, err := moemoe.ParseArgs(input.Raw)
				if err != nil {
					return err
				}
				first, ok := args.Get(0)
				if !ok {
					return errors.New("缺少整数参数")
				}
				number, err := strconv.Atoi(first)
				if err != nil {
					return fmt.Errorf("整数参数格式错误: %w", err)
				}
				result, err = event.SendText(ctx, strconv.Itoa(number))
				return err
			}); err != nil {
				t.Fatal(err)
			}
			received := make(chan *moemoe.MessageEvent, 1)
			if err := backend.OnGroupAtMessage(func(_ context.Context, event *moemoe.MessageEvent) error {
				received <- event
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			peer := dialCallPeer(t, ctx, url, "test-bot")
			writeEventFrame(t, ctx, peer, readyFrame)
			content, err := json.Marshal(tc.content)
			if err != nil {
				t.Fatal(err)
			}
			frame := strings.Replace(groupAtFrame, `" <@bot-openid> /ping "`, string(content), 1)
			writeEventFrame(t, ctx, peer, frame)
			if event := receiveMessage(t, ctx, received); event.Data.Content != tc.content {
				t.Fatalf("普通事件回调未收到原始正文: %q", event.Data.Content)
			}

			if tc.errText == "" {
				call := peer.nextCall(t, ctx)
				var body struct {
					Content string `json:"content"`
					MsgType int    `json:"msg_type"`
					MsgID   string `json:"msg_id"`
				}
				if err := json.Unmarshal(call.Body, &body); err != nil {
					t.Fatal(err)
				}
				if call.Method != http.MethodPost || call.Path != "/v2/groups/group-test/messages" ||
					string(call.Passive) != `"auto"` || body.Content != tc.reply ||
					body.MsgType != 0 || body.MsgID != "message-test" {
					t.Fatalf("命令的文本请求不符: %+v，body=%s", call, call.Body)
				}
				// 处理函数等待回执时，命令注册也不能被执行锁阻塞。
				if err := backend.OnCommand("other", func(context.Context, *moemoe.MessageEvent, moemoe.CommandInput) error { return nil }); err != nil {
					t.Fatal(err)
				}
				peer.reply(t, ctx, call.Echo, 200, `{"id":"command-reply"}`, "command-trace")
			}
			got := awaitCall(t, ctx, completed)
			if tc.errText == "" {
				if got.err != nil || string(got.result.Body) != `{"id":"command-reply"}` || got.result.Trace != "command-trace" {
					t.Fatalf("命令未收到文本发送回执: %+v", got)
				}
			} else if got.err == nil || !strings.Contains(got.err.Error(), tc.errText) {
				t.Fatalf("参数错误不明确: %v", got.err)
			}
			if tc.name == "invalid integer" {
				var numErr *strconv.NumError
				if !errors.As(got.err, &numErr) {
					t.Fatalf("参数错误未保留转换原因: %v", got.err)
				}
			}
			if tc.name == "unclosed quote" && !errors.Is(got.err, moemoe.ErrUnclosedQuote) {
				t.Fatalf("引号错误丢失原因: %v", got.err)
			}
			if tc.name == "incomplete escape" && !errors.Is(got.err, moemoe.ErrIncompleteEscape) {
				t.Fatalf("转义错误丢失原因: %v", got.err)
			}
			if err := backend.Close(); err != nil {
				t.Fatal(err)
			}
			if tc.errText != "" && (strings.Count(logs.String(), "handler failed:") != 1 ||
				!strings.Contains(logs.String(), tc.errText) || !strings.Contains(logs.String(), "number")) {
				t.Fatalf("命令失败未在回调边界记录一次: %s", logs.String())
			}
			select {
			case _, ok := <-peer.calls:
				if ok {
					t.Fatal("命令产生了额外发送，或参数错误触发了自动回复")
				}
			case <-ctx.Done():
				t.Fatal("关闭后测试连接未退出")
			}
		})
	}
}

// 对应 seasun 欢迎语的 rest()、服务器后查询文本的 rest(1) 和激活码备注的 rest(2)。
func TestCommandFreeTextReply(t *testing.T) {
	for _, tc := range []struct {
		name  string
		raw   string
		start int
		want  string
	}{
		{"whole text", "  欢迎 \"张 三\"\n  加入群聊！[@QQ]  ", 0, "欢迎 \"张 三\"\n  加入群聊！[@QQ]"},
		{"after server", "\"长 安\"  \"角色 名\"\n  更多 文字", 1, "角色 名 更多 文字"},
		{"remark", "2 3 \"保留  内部空格\"\n  下一段", 2, "保留  内部空格 下一段"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend, url, ctx := newCallServer(t)
			completed := make(chan callResult, 1)
			if err := backend.OnCommand("text", func(ctx context.Context, event *moemoe.MessageEvent, input moemoe.CommandInput) (err error) {
				var result moemoe.Result
				defer func() { completed <- callResult{result, err} }()
				args, err := moemoe.ParseArgs(input.Raw)
				if err != nil {
					return err
				}
				result, err = event.SendText(ctx, args.Rest(tc.start))
				return err
			}); err != nil {
				t.Fatal(err)
			}
			peer := dialCallPeer(t, ctx, url, "test-bot")
			content, err := json.Marshal("/text " + tc.raw)
			if err != nil {
				t.Fatal(err)
			}
			writeEventFrame(t, ctx, peer, strings.Replace(groupAtFrame, `" <@bot-openid> /ping "`, string(content), 1))
			call := peer.nextCall(t, ctx)
			var body struct {
				Content string `json:"content"`
				MsgID   string `json:"msg_id"`
			}
			if err := json.Unmarshal(call.Body, &body); err != nil {
				t.Fatal(err)
			}
			if call.Method != http.MethodPost || call.Path != "/v2/groups/group-test/messages" ||
				string(call.Passive) != `"auto"` || body.MsgID != "message-test" || body.Content != tc.want {
				t.Fatalf("自由文本回复不符: call=%+v body=%+v want=%q", call, body, tc.want)
			}
			peer.reply(t, ctx, call.Echo, 200, `{"id":"free-text-reply"}`, "")
			if got := awaitCall(t, ctx, completed); got.err != nil {
				t.Fatalf("自由文本回复失败: %v", got.err)
			}
			if err := backend.Close(); err != nil {
				t.Fatal(err)
			}
			select {
			case _, ok := <-peer.calls:
				if ok {
					t.Fatal("自由文本回复产生了额外调用")
				}
			case <-ctx.Done():
				t.Fatal("关闭后测试连接未退出")
			}
		})
	}
}

func TestCommandAliasAndNicknameReply(t *testing.T) {
	backend, url, ctx := newCallServer(t)
	completed := make(chan callResult, 1)
	if err := backend.OnCommand("echo", func(ctx context.Context, event *moemoe.MessageEvent, input moemoe.CommandInput) error {
		result, err := event.SendText(ctx, input.Raw)
		completed <- callResult{result: result, err: err}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	received := make(chan *moemoe.MessageEvent, 1)
	if err := backend.OnGroupAtMessage(func(_ context.Context, event *moemoe.MessageEvent) error {
		received <- event
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	peer := dialCallPeer(t, ctx, url, "test-bot")
	if err := backend.SetCommandMatching([]string{"/", ""}, []string{"小助手"}); err != nil {
		t.Fatal(err)
	}
	if added, err := backend.AliasCommand("echo", "回声"); err != nil || len(added) != 1 {
		t.Fatalf("运行时追加别名失败: %q, %v", added, err)
	}
	const content = " <@bot-openid> 小助手，回声  \"a b\"\n  c  "
	encoded, err := json.Marshal(content)
	if err != nil {
		t.Fatal(err)
	}
	writeEventFrame(t, ctx, peer, readyFrame)
	writeEventFrame(t, ctx, peer, strings.Replace(groupAtFrame, `" <@bot-openid> /ping "`, string(encoded), 1))
	call := peer.nextCall(t, ctx)
	var body struct {
		Content string `json:"content"`
		MsgType int    `json:"msg_type"`
		MsgID   string `json:"msg_id"`
	}
	if err := json.Unmarshal(call.Body, &body); err != nil {
		t.Fatal(err)
	}
	if call.Method != http.MethodPost || call.Path != "/v2/groups/group-test/messages" ||
		string(call.Passive) != `"auto"` || body.MsgType != 0 || body.MsgID != "message-test" ||
		body.Content != "\"a b\"\n  c" {
		t.Fatalf("别名和昵称触发的回复不符: %+v, body=%s", call, call.Body)
	}
	if event := receiveMessage(t, ctx, received); event.Data.Content != content {
		t.Fatalf("普通回调未收到原始正文: %q", event.Data.Content)
	}
	peer.reply(t, ctx, call.Echo, 200, `{"id":"alias-reply"}`, "alias-trace")
	if got := awaitCall(t, ctx, completed); got.err != nil || string(got.result.Body) != `{"id":"alias-reply"}` {
		t.Fatalf("别名命令未收到回执: %+v", got)
	}
	if err := backend.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case _, ok := <-peer.calls:
		if ok {
			t.Fatal("一次别名匹配重复执行了命令")
		}
	case <-ctx.Done():
		t.Fatal("关闭后测试连接未退出")
	}
}

func TestCommandCloseCancelsAndWaits(t *testing.T) {
	for _, trigger := range []string{"name", "pattern invokes inner"} {
		t.Run(trigger, func(t *testing.T) {
			backend, url, ctx := newCallServer(t)
			started := make(chan context.Context, 1)
			release := make(chan struct{}, 1)
			defer close(release)
			finished := make(chan struct{})
			if err := backend.OnCommand("ping", func(commandCtx context.Context, _ *moemoe.MessageEvent, _ moemoe.CommandInput) error {
				started <- commandCtx
				<-commandCtx.Done()
				select {
				case <-release:
				case <-ctx.Done():
				}
				close(finished)
				return commandCtx.Err()
			}); err != nil {
				t.Fatal(err)
			}
			frame := groupAtFrame
			if trigger == "pattern invokes inner" {
				if err := backend.RegisterCommand(moemoe.Command{
					Name: "outer", Patterns: []string{`\A启动(?<name>ping)\z`}, PatternTimeout: time.Second,
					Handler: func(ctx context.Context, event *moemoe.MessageEvent, input moemoe.CommandInput) error {
						return backend.Invoke(ctx, event, input.Match.GroupByName("name").String(), "")
					},
				}); err != nil {
					t.Fatal(err)
				}
				frame = strings.Replace(frame, "/ping", "启动ping", 1)
			}
			peer := dialCallPeer(t, ctx, url, "test-bot")
			writeEventFrame(t, ctx, peer, readyFrame)
			writeEventFrame(t, ctx, peer, frame)
			var commandCtx context.Context
			select {
			case commandCtx = <-started:
			case <-ctx.Done():
				t.Fatal("命令未启动")
			}
			closed := make(chan error, 1)
			go func() { closed <- backend.Close() }()
			select {
			case <-commandCtx.Done():
				if !errors.Is(context.Cause(commandCtx), moemoe.ErrDisconnected) {
					t.Fatalf("命令未收到断线原因: %v", context.Cause(commandCtx))
				}
			case <-ctx.Done():
				t.Fatal("命令未被取消")
			}
			select {
			case err := <-closed:
				t.Fatalf("命令尚未完成清理，Close 已返回: %v", err)
			default:
			}
			release <- struct{}{}
			select {
			case err := <-closed:
				if err != nil {
					t.Fatal(err)
				}
			case <-ctx.Done():
				t.Fatal("命令清理后 Close 未返回")
			}
			select {
			case <-finished:
			default:
				t.Fatal("Close 返回时命令仍未退出")
			}
		})
	}
}

func TestCommandNameAndTrigger(t *testing.T) {
	srv := moemoe.NewServer("")
	if err := srv.SetCommandMatching([]string{"/", ""}, []string{"萌萌"}); err != nil {
		t.Fatal(err)
	}
	var gotTrigger, gotRaw string
	if err := srv.RegisterCommand(moemoe.Command{
		Name: "内部-表情包关键词",
		Handler: func(_ context.Context, _ *moemoe.MessageEvent, input moemoe.CommandInput) error {
			gotTrigger, gotRaw = input.Trigger, input.Raw
			return nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	added, err := srv.AliasCommand("内部-表情包关键词", "摸摸", "贴贴")
	if err != nil || len(added) != 2 {
		t.Fatalf("AliasCommand = %v, %v", added, err)
	}
	if got := srv.CommandName("摸摸"); got != "内部-表情包关键词" {
		t.Fatalf("CommandName(摸摸) = %q", got)
	}
	if got := srv.CommandName("内部-表情包关键词"); got != "内部-表情包关键词" {
		t.Fatalf("CommandName(主名) = %q", got)
	}
	if got := srv.CommandName("不存在"); got != "" {
		t.Fatalf("CommandName(不存在) = %q, want empty", got)
	}

	name, input, err := srv.MatchCommand(context.Background(), "萌萌，摸摸 你好")
	if err != nil || name != "内部-表情包关键词" || input.Trigger != "摸摸" || input.Raw != "你好" {
		t.Fatalf("MatchCommand = %q, %+v, %v", name, input, err)
	}
	ev := &moemoe.MessageEvent{Data: moemoe.MessageData{GroupOpenID: "g1"}}
	if err := srv.Invoke(context.Background(), ev, "贴贴", "世界"); err != nil {
		t.Fatal(err)
	}
	if gotTrigger != "贴贴" || gotRaw != "世界" {
		t.Fatalf("Invoke trigger=%q raw=%q, want 贴贴/世界", gotTrigger, gotRaw)
	}
	if err := srv.Close(); err != nil {
		t.Fatal(err)
	}
	if got := srv.CommandName("摸摸"); got != "" {
		t.Fatalf("关闭后 CommandName 应返回空串，实际 %q", got)
	}
}
