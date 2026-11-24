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
		{"missing argument", "/number", "", "缺少整数参数"},
		{"invalid integer", "/number nope", "", "整数参数格式错误"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			previousLogger := slog.Default()
			slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
			defer slog.SetDefault(previousLogger)

			backend, url, ctx := newCallServer(t)
			completed := make(chan callResult, 1)
			if err := backend.OnCommand("number", func(ctx context.Context, event *moemoe.GroupAtMessage, raw string) (err error) {
				var result moemoe.Result
				defer func() { completed <- callResult{result: result, err: err} }()
				args := strings.Fields(raw)
				if len(args) == 0 {
					return errors.New("缺少整数参数")
				}
				number, err := strconv.Atoi(args[0])
				if err != nil {
					return fmt.Errorf("整数参数格式错误: %w", err)
				}
				result, err = event.SendText(ctx, strconv.Itoa(number))
				return err
			}); err != nil {
				t.Fatal(err)
			}
			received := make(chan *moemoe.GroupAtMessage, 1)
			if err := backend.OnGroupAtMessage(func(_ context.Context, event *moemoe.GroupAtMessage) error {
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
			if event := receiveGroupAt(t, ctx, received); event.Data.Content != tc.content {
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
				if err := backend.OnCommand("other", func(context.Context, *moemoe.GroupAtMessage, string) error { return nil }); err != nil {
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
			if err := backend.Close(); err != nil {
				t.Fatal(err)
			}
			if tc.errText != "" && (strings.Count(logs.String(), `"error":`) != 1 ||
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

func TestCommandAliasAndNicknameReply(t *testing.T) {
	backend, url, ctx := newCallServer(t)
	completed := make(chan callResult, 1)
	if err := backend.OnCommand("echo", func(ctx context.Context, event *moemoe.GroupAtMessage, raw string) error {
		result, err := event.SendText(ctx, raw)
		completed <- callResult{result: result, err: err}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	received := make(chan *moemoe.GroupAtMessage, 1)
	if err := backend.OnGroupAtMessage(func(_ context.Context, event *moemoe.GroupAtMessage) error {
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
	if event := receiveGroupAt(t, ctx, received); event.Data.Content != content {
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
	backend, url, ctx := newCallServer(t)
	started := make(chan context.Context, 1)
	release := make(chan struct{}, 1)
	defer close(release)
	finished := make(chan struct{})
	if err := backend.OnCommand("ping", func(commandCtx context.Context, _ *moemoe.GroupAtMessage, _ string) error {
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
	peer := dialCallPeer(t, ctx, url, "test-bot")
	writeEventFrame(t, ctx, peer, readyFrame)
	writeEventFrame(t, ctx, peer, groupAtFrame)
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
}
