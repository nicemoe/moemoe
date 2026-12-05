package moemoe_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nicemoe/moemoe"
)

var referencePermissions = map[string]moemoe.Permission{
	"everybody": moemoe.Everybody, "nobody": moemoe.Nobody,
	"group": moemoe.Group, "private": moemoe.Private,
	"group_owner": moemoe.GroupOwner, "group_admin": moemoe.GroupAdmin,
	"superuser":         moemoe.Superuser,
	"group_superuser":   moemoe.Group.And(moemoe.Superuser),
	"private_superuser": moemoe.Private.And(moemoe.Superuser),
	"manager":           moemoe.Superuser.Or(moemoe.GroupAdmin), "not_group": moemoe.Group.Not(),
}

func TestMessagePermissionsMatchPythonReference(t *testing.T) {
	raw, err := os.ReadFile("testdata/permissions.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference struct {
		Events []struct {
			Name        string
			Payload     json.RawMessage
			OpenID      string
			Superusers  []string
			Text        string
			ToMe        bool `json:"to_me"`
			IsGroup     bool `json:"is_group"`
			Role        string
			UserOpenID  string `json:"user_openid"`
			Permissions map[string]bool
		}
	}
	if err := json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	if len(reference.Events) != 57 {
		t.Fatalf("事件对照样本数变化: %d", len(reference.Events))
	}
	backend, url, ctx := newCallServer(t)
	received := make(chan *moemoe.MessageEvent, 1)
	atReceived := make(chan *moemoe.MessageEvent, len(reference.Events))
	if err := backend.OnMessage(func(_ context.Context, event *moemoe.MessageEvent) error {
		received <- event
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := backend.OnGroupAtMessage(func(_ context.Context, event *moemoe.MessageEvent) error {
		atReceived <- event
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	peer := dialCallPeer(t, ctx, url, "test-bot")
	for _, tc := range reference.Events {
		t.Run(tc.Name, func(t *testing.T) {
			openid, err := json.Marshal(tc.OpenID)
			if err != nil {
				t.Fatal(err)
			}
			writeEventFrame(t, ctx, peer, strings.Replace(readyFrame, `"bot-openid"`, string(openid), 1))
			writeEventFrame(t, ctx, peer, `{"type":"event","app_id":"event-app","payload":`+string(tc.Payload)+`}`)
			event := receiveMessage(t, ctx, received)
			if event.Text() != tc.Text || event.ToMe() != tc.ToMe || event.IsGroup() != tc.IsGroup ||
				event.Role() != tc.Role || event.UserOpenID() != tc.UserOpenID {
				t.Fatalf("事件属性与 Python 不符: text=%q to_me=%v group=%v role=%q user=%q",
					event.Text(), event.ToMe(), event.IsGroup(), event.Role(), event.UserOpenID())
			}
			if string(event.Payload) != string(tc.Payload) {
				t.Fatal("完整 payload 被改变")
			}
			for name, want := range tc.Permissions {
				if got := referencePermissions[name](event, tc.Superusers); got != want {
					t.Errorf("权限 %s: got=%v want=%v", name, got, want)
				}
			}
			if event.Type == "GROUP_AT_MESSAGE_CREATE" {
				at := receiveMessage(t, ctx, atReceived)
				if at == event || at.Type != event.Type {
					t.Fatal("回调事件未隔离或类型错误")
				}
				at.Payload[0] = 'x'
				at.Bot.Ready[0] = 'x'
				*at.Seq = 0
				if event.Payload[0] == 'x' || event.Bot.Ready[0] == 'x' || *event.Seq != 42 {
					t.Fatal("一个回调修改了另一回调的快照")
				}
			}
		})
	}
	writeEventFrame(t, ctx, peer, `{"type":"event","app_id":"event-app","payload":{"t":"FRIEND_ADD","d":{}}}`)
	if err := peer.ws.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	if err := backend.Close(); err != nil {
		t.Fatal(err)
	}
	if len(atReceived) != 0 || len(received) != 0 {
		t.Fatal("回调接收了不属于其范围的事件")
	}
}

func TestPermissionCommandsMatchPythonReference(t *testing.T) {
	raw, err := os.ReadFile("testdata/permissions.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference struct {
		Dispatch []struct {
			Name        string
			Payload     json.RawMessage
			OpenID      *string
			Superusers  []string
			DefaultToMe *bool `json:"default_to_me"`
			CommandToMe *bool `json:"command_to_me"`
			Permission  string
			Denied      string
			Executed    []string
			Calls       []struct {
				Method  string
				Path    string
				Body    json.RawMessage
				Passive string
			}
		}
	}
	if err := json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	if len(reference.Dispatch) != 24 {
		t.Fatalf("命令对照样本数变化: %d", len(reference.Dispatch))
	}
	for _, tc := range reference.Dispatch {
		t.Run(tc.Name, func(t *testing.T) {
			backend, url, ctx := newCallServer(t)
			if tc.DefaultToMe != nil {
				if err := backend.SetCommandToMe(*tc.DefaultToMe); err != nil {
					t.Fatal(err)
				}
			}
			if err := backend.SetSuperusers(tc.Superusers); err != nil {
				t.Fatal(err)
			}
			if err := backend.SetCommandMatching([]string{"/"}, []string{"萌萌"}); err != nil {
				t.Fatal(err)
			}
			executed := make(chan string, 1)
			completed := make(chan callResult, 1)
			if err := backend.RegisterCommand(moemoe.Command{
				Name: "check", Aliases: []string{"alias"}, ToMe: tc.CommandToMe,
				Permission: referencePermissions[tc.Permission], Denied: tc.Denied,
				Handler: func(ctx context.Context, event *moemoe.MessageEvent, input moemoe.CommandInput) error {
					executed <- input.Raw
					result, err := event.SendText(ctx, "已执行："+input.Raw)
					completed <- callResult{result, err}
					return err
				},
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := backend.AliasCommand("check", "dynamic"); err != nil {
				t.Fatal(err)
			}
			observed := make(chan *moemoe.MessageEvent, 1)
			if err := backend.OnMessage(func(_ context.Context, event *moemoe.MessageEvent) error {
				observed <- event
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			peer := dialCallPeer(t, ctx, url, "test-bot")
			ready := readyFrame
			if tc.OpenID != nil {
				openid, err := json.Marshal(*tc.OpenID)
				if err != nil {
					t.Fatal(err)
				}
				ready = strings.Replace(ready, `"bot-openid"`, string(openid), 1)
			}
			writeEventFrame(t, ctx, peer, ready)
			writeEventFrame(t, ctx, peer, `{"type":"event","app_id":"event-app","payload":`+string(tc.Payload)+`}`)
			receiveMessage(t, ctx, observed) // 访问检查只影响命令，不消费普通回调。
			for _, want := range tc.Calls {
				got := peer.nextCall(t, ctx)
				var gotBody, wantBody any
				if err := json.Unmarshal(got.Body, &gotBody); err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(want.Body, &wantBody); err != nil {
					t.Fatal(err)
				}
				if got.Method != want.Method || got.Path != want.Path || string(got.Passive) != `"`+want.Passive+`"` ||
					!reflect.DeepEqual(gotBody, wantBody) {
					t.Fatalf("发送与 Python 不符: got=%+v body=%s want=%+v", got, got.Body, want)
				}
				peer.reply(t, ctx, got.Echo, 200, `{}`, "")
			}
			if len(tc.Executed) != 0 {
				if got := awaitCall(t, ctx, completed); got.err != nil {
					t.Fatal(got.err)
				}
			}
			if len(tc.Calls) == 0 {
				select {
				case call := <-peer.calls:
					t.Fatalf("静默拒绝产生了发送: %+v", call)
				case <-time.After(30 * time.Millisecond):
				}
			}
			if err := backend.Close(); err != nil {
				t.Fatal(err)
			}
			close(executed)
			var gotExecuted []string
			for raw := range executed {
				gotExecuted = append(gotExecuted, raw)
			}
			if !slices.Equal(gotExecuted, tc.Executed) {
				t.Fatalf("命令执行与 Python 不符: got=%q want=%q", gotExecuted, tc.Executed)
			}
			select {
			case _, ok := <-peer.calls:
				if ok {
					t.Fatal("发生额外发送")
				}
			case <-ctx.Done():
				t.Fatal("连接未退出")
			}
		})
	}
}

func TestPermissionFailuresAreReportedOnce(t *testing.T) {
	for _, cause := range []string{"denied send", "predicate panic"} {
		t.Run(cause, func(t *testing.T) {
			var logs bytes.Buffer
			previous := slog.Default()
			reported := make(chan struct{}, 1)
			slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{
				ReplaceAttr: func(_ []string, attr slog.Attr) slog.Attr {
					if attr.Key == slog.MessageKey && (strings.Contains(attr.Value.String(), "handler failed:") || strings.Contains(attr.Value.String(), "handler panicked:")) {
						reported <- struct{}{}
					}
					return attr
				},
			})))
			defer slog.SetDefault(previous)
			backend, url, ctx := newCallServer(t)
			permission := moemoe.Nobody
			if cause == "predicate panic" {
				permission = func(*moemoe.MessageEvent, []string) bool { panic("permission-test-panic") }
			}
			if err := backend.RegisterCommand(moemoe.Command{
				Name: "ping", Permission: permission, Denied: "无权限",
				Handler: func(context.Context, *moemoe.MessageEvent, moemoe.CommandInput) error {
					return errors.New("unexpected-handler")
				},
			}); err != nil {
				t.Fatal(err)
			}
			peer := dialCallPeer(t, ctx, url, "test-bot")
			writeEventFrame(t, ctx, peer, readyFrame)
			writeEventFrame(t, ctx, peer, groupAtFrame)
			if cause == "denied send" {
				call := peer.nextCall(t, ctx)
				peer.reply(t, ctx, call.Echo, 403, `{"err_code":40034006,"message":"test failure"}`, "permission-trace")
			}
			select {
			case <-reported:
			case <-ctx.Done():
				t.Fatal("失败未记录")
			}
			if err := backend.Close(); err != nil {
				t.Fatal(err)
			}
			output := logs.String()
			if strings.Count(output, `"level":"ERROR"`) != 1 || strings.Contains(output, "unexpected-handler") {
				t.Fatalf("命令失败记录次数或执行路径错误: %s", output)
			}
			if cause == "denied send" && (!strings.Contains(output, "permission-trace") || !strings.Contains(output, "40034006") ||
				!strings.Contains(output, "权限拒绝回复")) {
				t.Fatalf("拒绝发送失败丢失上下文: %s", output)
			}
			if cause == "predicate panic" && (!strings.Contains(output, "permission-test-panic") || !strings.Contains(output, "goroutine ")) {
				t.Fatalf("权限 panic 缺少原因或堆栈: %s", output)
			}
			select {
			case _, ok := <-peer.calls:
				if ok {
					t.Fatal("权限失败发生了自动补发")
				}
			case <-ctx.Done():
				t.Fatal("连接未退出")
			}
		})
	}
}
