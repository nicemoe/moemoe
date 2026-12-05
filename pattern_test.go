package moemoe_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nicemoe/moemoe"
)

func TestPatternMatchingMatchesPythonReference(t *testing.T) {
	raw, err := os.ReadFile("testdata/commands.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference struct {
		Cases []struct {
			Name                string
			Text                string
			Prefixes, Nicknames []string
			Commands            []struct {
				Name              string
				Aliases, Patterns []string
			}
			Expected struct {
				Name, Raw string
				Match     *struct {
					Full       string
					Start, End int
					Groups     map[string]*string
				}
			}
		}
	}
	if err := json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	if len(reference.Cases) != 89 {
		t.Fatalf("正则对照样本数变化: %d", len(reference.Cases))
	}
	for _, tc := range reference.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			backend := moemoe.NewServer("")
			if err := backend.SetCommandMatching(tc.Prefixes, tc.Nicknames); err != nil {
				t.Fatal(err)
			}
			for _, command := range tc.Commands {
				if err := backend.RegisterCommand(moemoe.Command{
					Name: command.Name, Aliases: command.Aliases, Patterns: command.Patterns, PatternTimeout: time.Second,
					Permission: func(*moemoe.MessageEvent, []string) bool {
						t.Error("只匹配时执行了权限检查")
						return false
					},
					Handler: func(context.Context, *moemoe.MessageEvent, moemoe.CommandInput) error {
						t.Error("只匹配时执行了命令")
						return nil
					},
				}); err != nil {
					t.Fatal(err)
				}
			}
			name, input, err := backend.MatchCommand(context.Background(), tc.Text)
			if err != nil || name != tc.Expected.Name || input.Raw != tc.Expected.Raw {
				t.Fatalf("匹配结果与 Python 不符: name=%q raw=%q err=%v; want=%+v", name, input.Raw, err, tc.Expected)
			}
			want := tc.Expected.Match
			if want == nil {
				if input.Match != nil {
					t.Fatal("按名称匹配或未匹配时携带了正则结果")
				}
				return
			}
			match := input.Match
			if match == nil || match.String() != want.Full || match.Index != want.Start || match.Index+match.Length != want.End {
				t.Fatalf("完整匹配或 Unicode 索引与 Python 不符: %+v; want=%+v", match, want)
			}
			for name, value := range want.Groups {
				group := match.GroupByName(name)
				if group == nil {
					t.Fatalf("命名捕获组 %q 丢失", name)
				}
				if value == nil {
					if len(group.Captures) != 0 {
						t.Fatalf("未参与的组 %q 被当作空字符串捕获", name)
					}
				} else if len(group.Captures) == 0 || group.String() != *value {
					t.Fatalf("组 %q: got=%q captures=%d want=%q", name, group.String(), len(group.Captures), *value)
				}
			}
		})
	}
}

func TestPatternRegistrationIsAtomicAndCopiesConfiguration(t *testing.T) {
	handler := func(context.Context, *moemoe.MessageEvent, moemoe.CommandInput) error { return nil }
	for _, tc := range []struct {
		name     string
		patterns []string
		timeout  time.Duration
	}{
		{"invalid second pattern", []string{"valid", "["}, time.Second},
		{"missing timeout", []string{"valid"}, 0},
		{"negative timeout", []string{"valid"}, -time.Second},
		{"unbounded timeout", []string{"valid"}, time.Duration(math.MaxInt64)},
		{"unsupported Python flag", []string{`(?ai)\AM[A-Z0-9]{11}\Z`}, time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := moemoe.NewServer("")
			if err := backend.RegisterCommand(moemoe.Command{Name: "check", Aliases: []string{"alias"},
				Patterns: tc.patterns, PatternTimeout: tc.timeout, Handler: handler}); err == nil {
				t.Fatal("无效的正则配置注册成功")
			}
			for _, text := range []string{"valid", "/check", "/alias"} {
				if name, _, err := backend.MatchCommand(context.Background(), text); name != "" || err != nil {
					t.Fatalf("失败注册留下了部分命令: %q %v", name, err)
				}
			}
			if err := backend.OnCommandWithAliases("check", []string{"alias"}, handler); err != nil {
				t.Fatalf("失败注册占用了名称: %v", err)
			}
		})
	}
	backend := moemoe.NewServer("")
	patterns := []string{`value(?<n>[0-9]+)`}
	if err := backend.RegisterCommand(moemoe.Command{Name: "check", Patterns: patterns, PatternTimeout: time.Second, Handler: handler}); err != nil {
		t.Fatal(err)
	}
	patterns[0] = "changed"
	if err := backend.RegisterCommand(moemoe.Command{Name: "check", Patterns: []string{"ghost"}, PatternTimeout: time.Second, Handler: handler}); err == nil {
		t.Fatal("重复命令注册成功")
	}
	for _, tc := range []struct{ text, name string }{{"value42", "check"}, {"changed", ""}, {"ghost", ""}} {
		if name, _, err := backend.MatchCommand(context.Background(), tc.text); err != nil || name != tc.name {
			t.Fatalf("配置修改或注册冲突改变了正则表: %q %v", name, err)
		}
	}
}

func TestPatternTimeoutAndCancellation(t *testing.T) {
	backend := moemoe.NewServer("")
	if err := backend.RegisterCommand(moemoe.Command{
		Name: "slow", Patterns: []string{`(a+)+$`}, PatternTimeout: time.Millisecond,
		Handler: func(context.Context, *moemoe.MessageEvent, moemoe.CommandInput) error { return nil },
	}); err != nil {
		t.Fatal(err)
	}
	if err := backend.RegisterCommand(moemoe.Command{
		Name: "fallback", Patterns: []string{`.*`}, PatternTimeout: time.Second,
		Handler: func(context.Context, *moemoe.MessageEvent, moemoe.CommandInput) error { return nil },
	}); err != nil {
		t.Fatal(err)
	}
	text := strings.Repeat("a", 48) + "!"
	name, input, err := backend.MatchCommand(context.Background(), text)
	var matchErr *moemoe.PatternMatchError
	if !errors.As(err, &matchErr) || matchErr.Command != "slow" || matchErr.Pattern != 1 ||
		!strings.Contains(err.Error(), "match timeout") || name != "" || input.Match != nil {
		t.Fatalf("超时未返回明确错误，或继续匹配了后续命令: %q %+v %v", name, input, err)
	}
	if strings.Contains(err.Error(), text) || !strings.Contains(errors.Unwrap(matchErr).Error(), text) {
		t.Fatal("显示错误泄露了输入正文，或原始错误未保留")
	}
	// 名称命中时不执行前面注册的正则，即使参数会使该正则超时。
	if name, input, err := backend.MatchCommand(context.Background(), "/fallback "+text); err != nil || name != "fallback" || input.Match != nil {
		t.Fatalf("名称匹配未优先于正则: %q %v", name, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	stop := time.AfterFunc(20*time.Millisecond, cancel)
	defer stop.Stop()
	defer cancel()
	if _, _, err := backend.MatchCommand(ctx, text); !errors.Is(err, context.Canceled) {
		t.Fatalf("搜索期间取消后丢失 context 原因: %v", err)
	}
	if _, _, err := backend.MatchCommand(ctx, "anything"); !errors.Is(err, context.Canceled) {
		t.Fatalf("已取消的搜索仍执行: %v", err)
	}
}

func TestPatternReplyAndNestedInvoke(t *testing.T) {
	for _, tc := range []struct {
		name, kind, content, raw, month, path string
	}{
		{"group at", "GROUP_AT_MESSAGE_CREATE", " <@bot-openid> 小助手，充值12 后续文字", "充值12", "12", "/v2/groups/group-test/messages"},
		{"ordinary group", "GROUP_MESSAGE_CREATE", "<@!bot-openid> 续费3", "续费3", "3", "/v2/groups/group-test/messages"},
		{"private", "C2C_MESSAGE_CREATE", "在线充值7", "在线充值7", "7", "/v2/users/sender-test/messages"},
		{"name ignores malformed quote", "GROUP_AT_MESSAGE_CREATE", `/充值 "unclosed`, `"unclosed`, "", "/v2/groups/group-test/messages"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend, url, ctx := newCallServer(t)
			if err := backend.SetCommandMatching([]string{"/"}, []string{"小助手"}); err != nil {
				t.Fatal(err)
			}
			completed := make(chan callResult, 1)
			var outerCtx context.Context
			var outerEvent *moemoe.MessageEvent
			if err := backend.OnCommand("reply", func(ctx context.Context, event *moemoe.MessageEvent, input moemoe.CommandInput) error {
				if ctx != outerCtx || event != outerEvent || input.Match != nil || input.Raw != tc.raw {
					return fmt.Errorf("嵌套 Invoke 改变了 context、事件或输入: %+v", input)
				}
				_, err := event.SendText(ctx, input.Raw)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if err := backend.RegisterCommand(moemoe.Command{
				Name: "续费", Aliases: []string{"充值"},
				Patterns:       []string{`\A(?:续费|在线充值|充值)(?<month>[0-9]+)(?=[\s\x1c-\x1f]|\z)`},
				PatternTimeout: time.Second,
				Handler: func(ctx context.Context, event *moemoe.MessageEvent, input moemoe.CommandInput) (err error) {
					defer func() { completed <- callResult{err: err} }()
					outerCtx, outerEvent = ctx, event
					if input.Raw != tc.raw || (input.Match != nil) != (tc.month != "") {
						return fmt.Errorf("命令收到错误的输入: %+v", input)
					}
					if input.Match != nil {
						group := input.Match.GroupByName("month")
						if group == nil || group.String() != tc.month {
							return fmt.Errorf("命令丢失 month 捕获组: %+v", group)
						}
					}
					err = backend.Invoke(ctx, event, "reply", "  "+input.Raw+"  ")
					if input.Match != nil && input.Match.GroupByName("month").String() != tc.month {
						return errors.New("嵌套调用改变了外层匹配结果")
					}
					return err
				},
			}); err != nil {
				t.Fatal(err)
			}
			peer := dialCallPeer(t, ctx, url, "test-bot")
			content, err := json.Marshal(tc.content)
			if err != nil {
				t.Fatal(err)
			}
			frame := strings.Replace(groupAtFrame, `" <@bot-openid> /ping "`, string(content), 1)
			frame = strings.Replace(frame, "GROUP_AT_MESSAGE_CREATE", tc.kind, 1)
			if tc.kind == "C2C_MESSAGE_CREATE" {
				frame = strings.Replace(frame, `"group_openid":"group-test",`, "", 1)
			}
			writeEventFrame(t, ctx, peer, readyFrame)
			writeEventFrame(t, ctx, peer, frame)
			call := peer.nextCall(t, ctx)
			var body struct {
				Content string `json:"content"`
				MsgID   string `json:"msg_id"`
			}
			if err := json.Unmarshal(call.Body, &body); err != nil {
				t.Fatal(err)
			}
			if call.Method != http.MethodPost || call.Path != tc.path || string(call.Passive) != `"auto"` ||
				body.Content != tc.raw || body.MsgID != "message-test" {
				t.Fatalf("正则或嵌套 Invoke 的回复不符: %+v body=%s", call, call.Body)
			}
			peer.reply(t, ctx, call.Echo, 200, `{}`, "")
			if got := awaitCall(t, ctx, completed); got.err != nil {
				t.Fatal(got.err)
			}
			if err := backend.Close(); err != nil {
				t.Fatal(err)
			}
			select {
			case _, ok := <-peer.calls:
				if ok {
					t.Fatal("正则或嵌套 Invoke 产生了额外回复")
				}
			case <-ctx.Done():
				t.Fatal("关闭后测试连接未退出")
			}
		})
	}
}

func TestPatternMatchAfterIdleNoFalseTimeout(t *testing.T) {
	backend := moemoe.NewServer("")
	if err := backend.RegisterCommand(moemoe.Command{
		Name:           "机器人开关",
		Patterns:       []string{`\A(?<act>启用|停用)萌萌(?=[\s\x1c-\x1f]|\z)`},
		PatternTimeout: 500 * time.Millisecond,
		Handler:        func(context.Context, *moemoe.MessageEvent, moemoe.CommandInput) error { return nil },
	}); err != nil {
		t.Fatal(err)
	}
	// 使用以“启”开头但不匹配的文本，确保越过首字预筛、真实进入 regexp2 引擎以测试时钟唤醒竞态。
	const input = `启用其他未知内容测试`
	if name, _, err := backend.MatchCommand(context.Background(), input); err != nil || name != "" {
		t.Fatalf("预热匹配失败: name=%q err=%v", name, err)
	}
	// 等待 regexp2 的 fastclock 后台时钟停表（含预热探针 2s+1.1s 余量），再超出 PatternTimeout 触发唤醒竞态窗口。
	time.Sleep(3800 * time.Millisecond)

	const workers = 128
	start := make(chan struct{})
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if name, _, err := backend.MatchCommand(context.Background(), input); err != nil || name != "" {
				errs <- fmt.Errorf("name=%q err=%w", name, err)
			}
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("闲置唤醒并发匹配出现误报: %v", err)
	}
}
