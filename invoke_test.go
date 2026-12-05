package moemoe_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/nicemoe/moemoe"
)

func TestInvokeMatchesPythonReference(t *testing.T) {
	raw, err := os.ReadFile("testdata/commands.json")
	if err != nil {
		t.Fatal(err)
	}
	type execution struct {
		Raw     string
		Matched bool
	}
	var reference struct {
		Invoke []struct {
			Name               string
			Invoke, Text       *string
			Payload            json.RawMessage
			ToMe               *bool `json:"to_me"`
			Permission, Denied string
			Superusers         []string
			Executed           []execution
			Missing            bool
			Calls              []struct {
				Method, Path, Passive string
				Body                  json.RawMessage
			}
		}
	}
	if err := json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	if len(reference.Invoke) != 21 {
		t.Fatalf("Invoke 样本数变化: %d", len(reference.Invoke))
	}
	for _, tc := range reference.Invoke {
		t.Run(tc.Name, func(t *testing.T) {
			backend, url, ctx := newCallServer(t)
			if err := backend.SetSuperusers(tc.Superusers); err != nil {
				t.Fatal(err)
			}
			executed := make(chan execution, 1)
			completed := make(chan error, 1)
			if err := backend.RegisterCommand(moemoe.Command{
				Name: "check", Aliases: []string{"alias", "", "two words"},
				Patterns: []string{`value(?<n>[0-9]+)`}, PatternTimeout: time.Second,
				ToMe: tc.ToMe, Permission: referencePermissions[tc.Permission], Denied: tc.Denied,
				Handler: func(ctx context.Context, event *moemoe.MessageEvent, input moemoe.CommandInput) error {
					executed <- execution{Raw: input.Raw, Matched: input.Match != nil}
					_, err := event.SendText(ctx, "已执行："+input.Raw)
					return err
				},
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := backend.AliasCommand("check", "dynamic"); err != nil {
				t.Fatal(err)
			}
			name, text := "check", "value42"
			if tc.Invoke != nil {
				name = *tc.Invoke
			}
			if tc.Text != nil {
				text = *tc.Text
			}
			if err := backend.OnMessage(func(ctx context.Context, event *moemoe.MessageEvent) error {
				completed <- backend.Invoke(ctx, event, name, text)
				return nil // 此测试由调用方检查错误，不交给日志处理。
			}); err != nil {
				t.Fatal(err)
			}
			peer := dialCallPeer(t, ctx, url, "test-bot")
			writeEventFrame(t, ctx, peer, readyFrame)
			writeEventFrame(t, ctx, peer, `{"type":"event","app_id":"event-app","payload":`+string(tc.Payload)+`}`)
			for _, want := range tc.Calls {
				got := peer.nextCall(t, ctx)
				var gotBody, wantBody any
				if err := json.Unmarshal(got.Body, &gotBody); err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(want.Body, &wantBody); err != nil {
					t.Fatal(err)
				}
				if got.Method != want.Method || got.Path != want.Path || string(got.Passive) != `"`+want.Passive+`"` || !reflect.DeepEqual(gotBody, wantBody) {
					t.Fatalf("Invoke 发送与 Python 不符: got=%+v body=%s want=%+v", got, got.Body, want)
				}
				peer.reply(t, ctx, got.Echo, 200, `{}`, "")
			}
			select {
			case err := <-completed:
				if tc.Missing {
					if !errors.Is(err, moemoe.ErrCommandNotFound) {
						t.Fatalf("未注册命令错误丢失: %v", err)
					}
				} else if err != nil {
					t.Fatal(err)
				}
			case <-ctx.Done():
				t.Fatal("Invoke 未完成")
			}
			if err := backend.Close(); err != nil {
				t.Fatal(err)
			}
			close(executed)
			gotExecuted := []execution{}
			for got := range executed {
				gotExecuted = append(gotExecuted, got)
			}
			if !reflect.DeepEqual(gotExecuted, tc.Executed) {
				t.Fatalf("Invoke 执行与 Python 不符: got=%+v want=%+v", gotExecuted, tc.Executed)
			}
			select {
			case _, ok := <-peer.calls:
				if ok {
					t.Fatal("Invoke 发生额外发送")
				}
			case <-ctx.Done():
				t.Fatal("连接未结束")
			}
		})
	}
}

func TestInvokePreservesContextErrorsAndNestedInput(t *testing.T) {
	backend := moemoe.NewServer("")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	event := &moemoe.MessageEvent{Type: "C2C_MESSAGE_CREATE"}
	wantErr := errors.New("inner failure")
	if err := backend.OnCommandWithAliases("inner", []string{"alias"}, func(gotCtx context.Context, gotEvent *moemoe.MessageEvent, input moemoe.CommandInput) error {
		if gotCtx != ctx || gotEvent != event || input.Raw != `"unclosed` || input.Match != nil {
			t.Error("Invoke 改变了 context、事件或原文输入")
		}
		if err := backend.OnCommand("registered-in-handler", func(context.Context, *moemoe.MessageEvent, moemoe.CommandInput) error { return nil }); err != nil {
			t.Error(err)
		}
		return wantErr
	}); err != nil {
		t.Fatal(err)
	}
	if err := backend.OnCommand("outer", func(ctx context.Context, event *moemoe.MessageEvent, input moemoe.CommandInput) error {
		return backend.Invoke(ctx, event, "alias", " \"unclosed ")
	}); err != nil {
		t.Fatal(err)
	}
	err := backend.Invoke(ctx, event, "outer", "outer text")
	if !errors.Is(err, wantErr) || !strings.Contains(err.Error(), `"outer"`) || !strings.Contains(err.Error(), `"inner"`) {
		t.Fatalf("嵌套调用丢失原错误或主命令名: %v", err)
	}
	cancel()
	if err := backend.Invoke(ctx, event, "outer", ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("取消后仍执行 Invoke: %v", err)
	}
	if err := backend.Invoke(context.Background(), nil, "outer", ""); err == nil {
		t.Fatal("空事件未返回错误")
	}
}
