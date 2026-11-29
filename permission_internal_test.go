package moemoe

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

func TestPermissionShortCircuit(t *testing.T) {
	for _, tc := range []struct {
		name  string
		left  bool
		or    bool
		want  bool
		calls int
	}{
		{"false and", false, false, false, 0},
		{"true and", true, false, true, 1},
		{"false or", false, true, true, 1},
		{"true or", true, true, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			left := Permission(func(*MessageEvent, []string) bool { return tc.left })
			right := Permission(func(*MessageEvent, []string) bool { calls++; return true })
			combined := left.And(right)
			if tc.or {
				combined = left.Or(right)
			}
			if got := combined(&MessageEvent{}, nil); got != tc.want || calls != tc.calls {
				t.Fatalf("组合结果或短路不符: result=%v calls=%d", got, calls)
			}
		})
	}
}

func TestRejectedCommandDoesNotFallThroughToPatterns(t *testing.T) {
	for _, tc := range []struct {
		name, text, kind string
		permission       Permission
	}{
		{"name permission", "/check", "GROUP_AT_MESSAGE_CREATE", Nobody},
		{"pattern permission", "match", "GROUP_AT_MESSAGE_CREATE", Nobody},
		{"name to_me", "/check", "GROUP_MESSAGE_CREATE", Everybody},
		{"pattern to_me", "match", "GROUP_MESSAGE_CREATE", Everybody},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := NewServer("")
			handler := func(context.Context, *MessageEvent, CommandInput) error {
				return errors.New("执行了被拒绝的命令或后续正则")
			}
			if err := backend.RegisterCommand(Command{Name: "check", Patterns: []string{"match"},
				PatternTimeout: time.Second, Permission: tc.permission, Handler: handler}); err != nil {
				t.Fatal(err)
			}
			toMe := false
			if err := backend.RegisterCommand(Command{Name: "fallback", Patterns: []string{`.*`},
				PatternTimeout: time.Second, ToMe: &toMe, Handler: handler}); err != nil {
				t.Fatal(err)
			}
			event := &MessageEvent{Type: tc.kind, Data: MessageData{GroupOpenID: "group-test", Content: tc.text}}
			if err := backend.dispatchCommand(context.Background(), event); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCommandAccessOrderAndConfigurationSnapshots(t *testing.T) {
	backend := NewServer("")
	handlerErr := errors.New("executed")
	handler := func(context.Context, *MessageEvent, CommandInput) error { return handlerErr }
	permissionCalls := 0
	permission := Permission(func(*MessageEvent, []string) bool { permissionCalls++; return false })
	if err := backend.RegisterCommand(Command{Name: "first", Handler: handler, Permission: permission, Denied: "无权限"}); err != nil {
		t.Fatal(err)
	}
	if err := backend.SetCommandToMe(false); err != nil {
		t.Fatal(err)
	}
	if err := backend.OnCommand("second", handler); err != nil {
		t.Fatal(err)
	}
	toMe := true
	aliases := []string{"alias"}
	config := Command{Name: "third", Aliases: aliases, Handler: handler, ToMe: &toMe}
	if err := backend.RegisterCommand(config); err != nil {
		t.Fatal(err)
	}
	toMe, aliases[0], config.Name = false, "changed", "changed"
	for _, name := range []string{"first", "third", "alias"} {
		event := &MessageEvent{Type: "GROUP_MESSAGE_CREATE", Data: MessageData{GroupOpenID: "group-test", Content: "/" + name}}
		if err := backend.dispatchCommand(context.Background(), event); err != nil {
			t.Fatalf("%s 的注册快照改变，或 to_me 拒绝后继续发送: %v", name, err)
		}
	}
	if permissionCalls != 0 {
		t.Fatal("to_me 未通过时仍判断权限")
	}
	event := &MessageEvent{Type: "GROUP_MESSAGE_CREATE", Data: MessageData{GroupOpenID: "group-test", Content: "/second"}}
	if err := backend.dispatchCommand(context.Background(), event); !errors.Is(err, handlerErr) {
		t.Fatalf("新的默认 ToMe 未生效或原错误丢失: %v", err)
	}
	// 首个命令已匹配但无权限时，不能换另一个前缀绕过权限。
	if err := backend.RegisterCommand(Command{Name: "check", Handler: handler, Permission: Nobody}); err != nil {
		t.Fatal(err)
	}
	if err := backend.OnCommand("/check", handler); err != nil {
		t.Fatal(err)
	}
	if err := backend.SetCommandMatching([]string{"/", ""}, nil); err != nil {
		t.Fatal(err)
	}
	event.Data.Content = "/check"
	if err := backend.dispatchCommand(context.Background(), event); err != nil {
		t.Fatalf("权限拒绝后匹配了另一个命令: %v", err)
	}
}

func TestSuperusersAreCopiedAndUpdatedOutsidePermissionLock(t *testing.T) {
	backend := NewServer("")
	users := []string{"sender-test"}
	if err := backend.SetSuperusers(users); err != nil {
		t.Fatal(err)
	}
	users[0] = "changed-by-caller"
	permissionCalls, handlerCalls := 0, 0
	if err := backend.RegisterCommand(Command{
		Name: "check",
		Permission: func(event *MessageEvent, users []string) bool {
			permissionCalls++
			allowed := Superuser(event, users)
			if len(users) > 0 {
				users[0] = "changed-by-predicate"
			}
			// 在回调内更新配置，不应持有服务锁，也不影响本次已取得的列表。
			if err := backend.SetCommandToMe(true); err != nil {
				t.Error(err)
			}
			return allowed
		},
		Handler: func(context.Context, *MessageEvent, CommandInput) error { handlerCalls++; return nil },
	}); err != nil {
		t.Fatal(err)
	}
	event := &MessageEvent{Type: "C2C_MESSAGE_CREATE", Data: MessageData{Content: "/check", Author: MessageAuthor{UserOpenID: "sender-test"}}}
	for range 2 {
		if err := backend.dispatchCommand(context.Background(), event); err != nil {
			t.Fatal(err)
		}
	}
	if err := backend.SetSuperusers(nil); err != nil {
		t.Fatal(err)
	}
	if err := backend.dispatchCommand(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	if permissionCalls != 3 || handlerCalls != 2 {
		t.Fatalf("超级用户列表被外部修改或更新未生效: permission=%d handler=%d", permissionCalls, handlerCalls)
	}
	if err := backend.Close(); err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{
		backend.SetSuperusers(users), backend.SetCommandToMe(false),
		backend.OnMessage(func(context.Context, *MessageEvent) error { return nil }),
		backend.RegisterCommand(Command{Name: "closed", Handler: func(context.Context, *MessageEvent, CommandInput) error { return nil }}),
	} {
		if !errors.Is(err, net.ErrClosed) {
			t.Fatalf("关闭后配置或注册未拒绝: %v", err)
		}
	}
	if err := NewServer("").OnMessage(nil); err == nil {
		t.Fatal("空消息回调注册成功")
	}
}
