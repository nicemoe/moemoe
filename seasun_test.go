package moemoe_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"moemoe"
	"moemoe/examples/seasun"
)

// 样本由 seasun 原始 UID、命令包装、错误提示及 moemoe 实际执行生成，见样例 README。
func TestSeasunIdentityMatchesPythonReference(t *testing.T) {
	raw, err := os.ReadFile("testdata/seasun_identity.json")
	if err != nil {
		t.Fatal(err)
	}
	type response struct {
		Status int             `json:"status"`
		Body   json.RawMessage `json:"body"`
		Trace  string          `json:"trace"`
	}
	var reference struct {
		Cases []struct {
			Name      string          `json:"name"`
			BotID     string          `json:"bot_id"`
			Prefixes  []string        `json:"prefixes"`
			Nicknames []string        `json:"nicknames"`
			Ready     json.RawMessage `json:"ready"`
			Event     json.RawMessage `json:"event"`
			Responses []response      `json:"responses"`
			Calls     []observedCall  `json:"calls"`
			Failures  []response      `json:"failures"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	if len(reference.Cases) == 0 {
		t.Fatal("没有 Python 对照样本")
	}
	for _, tc := range reference.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			var logs bytes.Buffer
			previousLogger := slog.Default()
			slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
			defer slog.SetDefault(previousLogger)
			backend, url, ctx := newCallServer(t)
			if err := backend.SetCommandMatching(tc.Prefixes, tc.Nicknames); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			if err := backend.OnCommandWithAliases("UID", []string{"uid", "openid", "GID", "gid"},
				func(ctx context.Context, event *moemoe.GroupAtMessage, raw string) error {
					err := seasun.Identity(ctx, event, raw)
					done <- err
					return err
				}); err != nil {
				t.Fatal(err)
			}
			peer := dialCallPeer(t, ctx, url, tc.BotID)
			if string(tc.Ready) != "null" {
				writeEventFrame(t, ctx, peer, string(tc.Ready))
			}
			writeEventFrame(t, ctx, peer, string(tc.Event))
			for index, want := range tc.Calls {
				got := peer.nextCall(t, ctx)
				var gotBody, wantBody any
				if err := json.Unmarshal(got.Body, &gotBody); err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(want.Body, &wantBody); err != nil {
					t.Fatal(err)
				}
				if got.Type != want.Type || got.Echo == "" || got.Method != want.Method ||
					got.Path != want.Path || string(got.Passive) != string(want.Passive) || !reflect.DeepEqual(gotBody, wantBody) {
					t.Fatalf("第 %d 次发送与 Python 不符: got=%+v body=%s want=%+v body=%s", index+1, got, got.Body, want, want.Body)
				}
				response := tc.Responses[index]
				peer.reply(t, ctx, got.Echo, response.Status, string(response.Body), response.Trace)
			}
			if len(tc.Calls) == 0 {
				if err := peer.ws.Ping(ctx); err != nil {
					t.Fatal(err)
				}
				select {
				case <-done:
					t.Fatal("未匹配或私聊事件执行了 UID 命令")
				case <-peer.calls:
					t.Fatal("未匹配或私聊事件产生了消息发送")
				case <-time.After(30 * time.Millisecond):
				}
			} else {
				select {
				case err := <-done:
					if len(tc.Failures) == 0 {
						if err != nil {
							t.Fatalf("成功回复返回错误: %v", err)
						}
					} else {
						var callErr *moemoe.CallError
						want := tc.Failures[0]
						var wantBody bytes.Buffer
						if err := json.Compact(&wantBody, want.Body); err != nil {
							t.Fatal(err)
						}
						if !errors.As(err, &callErr) || callErr.Status != want.Status || callErr.Trace != want.Trace || !bytes.Equal(callErr.Body, wantBody.Bytes()) {
							t.Fatalf("发送失败被吞掉或改变: %v", err)
						}
						if tc.Name == "notice-also-fails" && !strings.Contains(err.Error(), "notice-trace") {
							t.Fatalf("错误提示发送失败的原因丢失: %v", err)
						}
					}
				case <-ctx.Done():
					t.Fatal("UID 命令未结束")
				}
			}
			if err := backend.Close(); err != nil {
				t.Fatal(err)
			}
			select {
			case _, ok := <-peer.calls:
				if ok {
					t.Fatal("比 Python 原实现多发了消息")
				}
			case <-ctx.Done():
				t.Fatal("测试连接未退出")
			}
			wantLogs := 0
			if len(tc.Failures) != 0 {
				wantLogs = 1
			}
			if got := strings.Count(logs.String(), `"msg":"群 @ 消息回调失败"`); got != wantLogs {
				t.Fatalf("失败应在框架边界记录一次: got=%d want=%d logs=%s", got, wantLogs, logs.String())
			}
		})
	}
}
