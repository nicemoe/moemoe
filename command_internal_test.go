package moemoe

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"slices"
	"strings"
	"testing"
	"time"
)

// 预期来自 moemoe 0.0.8 的 Event.text 和 Registry.parse；这里只比较匹配与 args.raw。
func TestCommandMatching(t *testing.T) {
	for _, tc := range []struct {
		name    string
		openid  string
		content string
		matched bool
		args    string
	}{
		{"plain", "bot123", "/number 42", true, "42"},
		{"no arguments", "bot123", "/number", true, ""},
		{"space after prefix", "bot123", "/ number\t42", true, "42"},
		{"unicode name", "bot123", "/数字 42", true, "42"},
		{"unicode whitespace", "bot123", "\u3000/number\u00a042\u3000", true, "42"},
		{"control whitespace", "bot123", "\x1c/number\x1f42\x1e", true, "42"},
		{"raw arguments", "bot123", "/number  \"a b\"\n  c\\d  ", true, "\"a b\"\n  c\\d"},
		{"missing prefix", "bot123", "number 42", false, ""},
		{"other prefix", "bot123", "!number 42", false, ""},
		{"name suffix", "bot123", "/numbers 42", false, ""},
		{"case sensitive", "bot123", "/Number 42", false, ""},
		{"text before command", "bot123", "hello /number 42", false, ""},
		{"empty", "bot123", " \t ", false, ""},
		{"prefix only", "bot123", "/ ", false, ""},
		{"known mention", "bot-openid", " <@bot-openid> /number 42 ", true, "42"},
		{"known nickname mention", "bot-openid", " <@!bot-openid> /number 42 ", true, "42"},
		{"known mentions in arguments", "bot123", "/number <@bot123>42<@!bot123>", true, "42"},
		{"other mention", "bot123", "<@other123> /number 42", false, ""},
		{"other mention in arguments", "bot123", "/number <@other123>", true, "<@other123>"},
		{"before ready", "", " <@bot123> /number 42 ", true, "42"},
		{"before ready nickname mention", "", " <@!bot123> /number 42 ", true, "42"},
		{"before ready nonalphanumeric ID", "", "<@bot-openid> /number 42", false, ""},
		{"before ready removes one mention", "", "<@bot123> <@other123> /number 42", false, ""},
		{"before ready leaves later mentions", "", "/number <@bot123>", true, "<@bot123>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := NewServer("")
			called, args := 0, ""
			handler := func(_ context.Context, _ *MessageEvent, input CommandInput) error {
				called++
				args = input.Raw
				return nil
			}
			for _, name := range []string{"number", "数字"} {
				if err := backend.OnCommand(name, handler); err != nil {
					t.Fatal(err)
				}
			}
			event := &MessageEvent{Type: "GROUP_AT_MESSAGE_CREATE", Bot: BotInfo{OpenID: tc.openid}, Data: MessageData{Content: tc.content}}
			if err := backend.dispatchCommand(context.Background(), event); err != nil {
				t.Fatal(err)
			}
			if (called == 1) != tc.matched || called > 1 || args != tc.args {
				t.Fatalf("匹配结果: calls=%d args=%q，期望 matched=%v args=%q", called, args, tc.matched, tc.args)
			}
			if event.Data.Content != tc.content {
				t.Fatal("匹配修改了原始正文")
			}
		})
	}
}

func TestCommandRegistration(t *testing.T) {
	backend := NewServer("")
	wantErr := errors.New("command failure")
	handler := func(context.Context, *MessageEvent, CommandInput) error { return wantErr }
	for _, name := range []string{"", "two words", "trailing\t", "\u3000"} {
		if err := backend.OnCommand(name, handler); err == nil {
			t.Fatalf("无效命令名 %q 注册成功", name)
		}
	}
	if err := backend.OnCommand("nil", nil); err == nil {
		t.Fatal("空回调注册成功")
	}
	if err := backend.OnCommand("number", handler); err != nil {
		t.Fatal(err)
	}
	if err := backend.OnCommand("number", func(context.Context, *MessageEvent, CommandInput) error { return nil }); err == nil {
		t.Fatal("重复命令注册成功")
	}
	event := &MessageEvent{Type: "GROUP_AT_MESSAGE_CREATE", Data: MessageData{Content: "/number"}}
	if err := backend.dispatchCommand(context.Background(), event); !errors.Is(err, wantErr) {
		t.Fatalf("重复注册覆盖了原回调，或封装后丢失错误: %v", err)
	}
	if err := backend.Close(); err != nil {
		t.Fatal(err)
	}
	if err := backend.OnCommand("closed", handler); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("关闭后的注册应失败: %v", err)
	}
}

func TestCommandStaticAliasesAreRegisteredTogether(t *testing.T) {
	for _, aliases := range [][]string{{"fresh", "other"}, {"fresh", "fresh"}, {"fresh", "new"}} {
		backend := NewServer("")
		calls := 0
		handler := func(context.Context, *MessageEvent, CommandInput) error { calls++; return nil }
		if err := backend.OnCommand("other", handler); err != nil {
			t.Fatal(err)
		}
		if err := backend.OnCommandWithAliases("new", aliases, handler); err == nil {
			t.Fatalf("冲突或重复别名未拒绝整次注册: %q", aliases)
		}
		if err := backend.OnCommand("new", handler); err != nil {
			t.Fatalf("失败注册留下了主名: %v", err)
		}
		if err := backend.OnCommand("fresh", handler); err != nil {
			t.Fatalf("失败注册留下了别名: %v", err)
		}
	}
	backend := NewServer("")
	wantErr := errors.New("static alias error")
	aliases := []string{"alias", "", "two words"}
	if err := backend.OnCommandWithAliases("name", aliases, func(context.Context, *MessageEvent, CommandInput) error { return wantErr }); err != nil {
		t.Fatal(err)
	}
	aliases[0] = "changed"
	for _, name := range []string{"name", "alias"} {
		err := backend.dispatchCommand(context.Background(), &MessageEvent{Type: "GROUP_AT_MESSAGE_CREATE", Data: MessageData{Content: "/" + name}})
		if !errors.Is(err, wantErr) || !strings.Contains(err.Error(), `执行命令 "name"`) {
			t.Fatalf("静态别名未保留主命令及原始错误: %v", err)
		}
	}
	for _, text := range []string{"/", "/two words", "/changed"} {
		if err := backend.dispatchCommand(context.Background(), &MessageEvent{Type: "GROUP_AT_MESSAGE_CREATE", Data: MessageData{Content: text}}); err != nil {
			t.Fatalf("不可匹配的静态别名被触发: %q, %v", text, err)
		}
	}
}

func TestCommandAliases(t *testing.T) {
	var logs bytes.Buffer
	previousLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	defer slog.SetDefault(previousLogger)
	backend := NewServer("")
	wantErr := errors.New("alias handler failure")
	var received []string
	if err := backend.OnCommand("number", func(_ context.Context, _ *MessageEvent, input CommandInput) error {
		received = append(received, input.Raw)
		return wantErr
	}); err != nil {
		t.Fatal(err)
	}
	otherCalls := 0
	if err := backend.OnCommand("other", func(context.Context, *MessageEvent, CommandInput) error {
		otherCalls++
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	added, err := backend.AliasCommand("number", "n", "", "bad name", "other", "n", "number", "数字", "\x1c")
	if err != nil || !slices.Equal(added, []string{"n", "数字"}) {
		t.Fatalf("新增别名不符: %q, %v", added, err)
	}
	added, err = backend.AliasCommand("n", "num", "数字")
	if err != nil || !slices.Equal(added, []string{"num"}) {
		t.Fatalf("通过已有别名追加失败: %q, %v", added, err)
	}
	if strings.Count(logs.String(), "[Command] Skipped alias for number:") != 4 {
		t.Fatalf("无效或冲突别名应各记录一次，重复别名应静默跳过: %s", logs.String())
	}
	if err := backend.OnCommand("n", func(context.Context, *MessageEvent, CommandInput) error { return nil }); err == nil {
		t.Fatal("新命令覆盖了已有别名")
	}
	for _, name := range []string{"number", "n", "数字", "num"} {
		event := &MessageEvent{Type: "GROUP_AT_MESSAGE_CREATE", Data: MessageData{Content: "/" + name + " 42"}}
		err := backend.dispatchCommand(context.Background(), event)
		if !errors.Is(err, wantErr) || !strings.Contains(err.Error(), `执行命令 "number"`) {
			t.Fatalf("别名 %q 未调用同一命令或丢失主名与错误: %v", name, err)
		}
	}
	if !slices.Equal(received, []string{"42", "42", "42", "42"}) {
		t.Fatalf("别名改变了回调次数或参数: %q", received)
	}
	if err := backend.dispatchCommand(context.Background(), &MessageEvent{Type: "GROUP_AT_MESSAGE_CREATE", Data: MessageData{Content: "/other"}}); err != nil || otherCalls != 1 {
		t.Fatalf("冲突的别名覆盖了原命令: calls=%d err=%v", otherCalls, err)
	}
	if added, err := backend.AliasCommand("missing", "ghost"); !errors.Is(err, ErrCommandNotFound) || len(added) != 0 {
		t.Fatalf("未注册命令应返回 ErrCommandNotFound 且不新增别名: %q, %v", added, err)
	}
	if text := (&PatternMatchError{Command: "check", Pattern: 1}).Error(); !strings.Contains(text, "check") {
		t.Fatalf("空原因的 PatternMatchError 格式异常: %q", text)
	}
	if err := backend.dispatchCommand(context.Background(), &MessageEvent{Type: "GROUP_AT_MESSAGE_CREATE", Data: MessageData{Content: "/ghost"}}); err != nil || len(received) != 4 || otherCalls != 1 {
		t.Fatal("失败的别名注册留下了命令")
	}
	if err := backend.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := backend.AliasCommand("number", "closed"); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("关闭后应拒绝新增别名: %v", err)
	}
}

func TestCommandPrefixesAndNicknames(t *testing.T) {
	for _, tc := range []struct {
		name      string
		prefixes  []string
		nicknames []string
		text      string
		matched   bool
		args      string
	}{
		{"nickname and alias", []string{"/"}, []string{"萌萌"}, "萌萌，/n 42", true, "42"},
		{"nickname without separator", []string{"/"}, []string{"萌萌"}, "萌萌/number 42", true, "42"},
		{"mixed separators", []string{"/"}, []string{"萌萌"}, "萌萌,，:： /number 42", true, "42"},
		{"nickname still requires prefix", []string{"/"}, []string{"萌萌"}, "萌萌，number 42", false, ""},
		{"explicit empty prefix", []string{"/", ""}, []string{"萌萌"}, "萌萌：number 42", true, "42"},
		{"nickname is optional", []string{"/", ""}, []string{"萌萌"}, "number 42", true, "42"},
		{"custom prefix", []string{"!"}, nil, "!number 42", true, "42"},
		{"try later prefix", []string{"!", "!!"}, nil, "!!number 42", true, "42"},
		{"first nickname wins", []string{"/"}, []string{"萌", "萌萌"}, "萌萌，/number 42", false, ""},
		{"nickname order reversed", []string{"/"}, []string{"萌萌", "萌"}, "萌萌，/number 42", true, "42"},
		{"remove nickname once", []string{"/"}, []string{"萌萌"}, "萌萌萌萌，/number 42", false, ""},
		{"empty nickname", []string{"/"}, []string{"", "萌萌"}, ",/number 42", true, "42"},
		{"separator after tab is kept", []string{"/"}, []string{"萌萌"}, "萌萌 \t，/number 42", false, ""},
		{"empty prefixes disable names", nil, []string{"萌萌"}, "萌萌，/number 42", false, ""},
		{"no nickname configured", []string{"/"}, nil, "萌萌，/number 42", false, ""},
		{"nickname only", []string{"/", ""}, []string{"萌萌"}, "萌萌： ", false, ""},
		{"mention before nickname", []string{"/"}, []string{"萌萌"}, " <@bot123> 萌萌，/n 42 ", true, "42"},
		{"raw arguments", []string{"/"}, []string{"萌萌"}, "萌萌，/number \"a b\"\n  萌萌，c  ", true, "\"a b\"\n  萌萌，c"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend := NewServer("")
			called, args := 0, ""
			if err := backend.OnCommand("number", func(_ context.Context, _ *MessageEvent, input CommandInput) error {
				called++
				args = input.Raw
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := backend.AliasCommand("number", "n", "/number"); err != nil {
				t.Fatal(err)
			}
			if err := backend.SetCommandMatching(tc.prefixes, tc.nicknames); err != nil {
				t.Fatal(err)
			}
			event := &MessageEvent{Type: "GROUP_AT_MESSAGE_CREATE", Bot: BotInfo{OpenID: "bot123"}, Data: MessageData{Content: tc.text}}
			if err := backend.dispatchCommand(context.Background(), event); err != nil {
				t.Fatal(err)
			}
			if (called == 1) != tc.matched || called > 1 || args != tc.args {
				t.Fatalf("匹配结果: calls=%d args=%q，期望 matched=%v args=%q", called, args, tc.matched, tc.args)
			}
			if event.Data.Content != tc.text {
				t.Fatal("昵称或前缀匹配改变了事件正文")
			}
		})
	}
}

func TestCommandPrefixOrder(t *testing.T) {
	backend := NewServer("")
	var called []string
	for _, name := range []string{"number", "/number"} {
		if err := backend.OnCommand(name, func(context.Context, *MessageEvent, CommandInput) error {
			called = append(called, name)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		prefixes []string
		want     string
	}{
		{[]string{"/", ""}, "number"},
		{[]string{"", "/"}, "/number"},
	} {
		called = nil
		if err := backend.SetCommandMatching(tc.prefixes, nil); err != nil {
			t.Fatal(err)
		}
		if err := backend.dispatchCommand(context.Background(), &MessageEvent{Type: "GROUP_AT_MESSAGE_CREATE", Data: MessageData{Content: "/number 42"}}); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(called, []string{tc.want}) {
			t.Fatalf("未选择首个命中命令的前缀: prefixes=%q calls=%q", tc.prefixes, called)
		}
	}
}

func TestCommandMatchingCopiesConfiguration(t *testing.T) {
	backend := NewServer("")
	called := 0
	if err := backend.OnCommand("number", func(context.Context, *MessageEvent, CommandInput) error {
		called++
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	prefixes, nicknames := []string{"/"}, []string{"萌萌"}
	if err := backend.SetCommandMatching(prefixes, nicknames); err != nil {
		t.Fatal(err)
	}
	prefixes[0], nicknames[0] = "!", "新昵称"
	for _, text := range []string{"萌萌，/number", "新昵称，!number"} {
		if err := backend.dispatchCommand(context.Background(), &MessageEvent{Type: "GROUP_AT_MESSAGE_CREATE", Data: MessageData{Content: text}}); err != nil {
			t.Fatal(err)
		}
	}
	if called != 1 {
		t.Fatalf("修改传入列表影响了已保存配置: calls=%d", called)
	}
	if err := backend.SetCommandMatching(prefixes, nicknames); err != nil {
		t.Fatal(err)
	}
	if err := backend.dispatchCommand(context.Background(), &MessageEvent{Type: "GROUP_AT_MESSAGE_CREATE", Data: MessageData{Content: "新昵称，!number"}}); err != nil || called != 2 {
		t.Fatalf("配置替换未生效: calls=%d err=%v", called, err)
	}
	if err := backend.Close(); err != nil {
		t.Fatal(err)
	}
	if err := backend.SetCommandMatching(nil, nil); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("关闭后应拒绝修改匹配配置: %v", err)
	}
}

func TestPatternPrefilterDerivationAndSafety(t *testing.T) {
	// 验证各类锚定正则都能正确推导出首/尾字预筛，且对非锚定、多行或空匹配正则保守不预筛。
	for _, tc := range []struct {
		name         string
		expr         string
		wantStart    bool
		wantEnd      bool
		shouldPass   []string
		shouldReject []string
	}{
		{
			name:         "start anchored alternation",
			expr:         `\A(?<act>启用|停用)萌萌(?=[\s\x1c-\x1f]|\z)`,
			wantStart:    true,
			shouldPass:   []string{"启用萌萌", "停用其他"},
			shouldReject: []string{`<faceType=6,faceId="0">`, "哈哈哈哈", ""},
		},
		{
			name:         "case insensitive anchored",
			expr:         `(?i)\AM[A-Z0-9]{11}\z`,
			wantStart:    true,
			wantEnd:      true,
			shouldPass:   []string{"M23456789ABC", "m23456789abc"},
			shouldReject: []string{"X23456789ABC", "M23456789AB!", ""},
		},
		{
			name:         "end anchored suffix",
			expr:         `\A(?<kungfu>[一-龥]{2,5})\s*宏\z`,
			wantStart:    true,
			wantEnd:      true,
			shouldPass:   []string{"冰心宏", "太虚剑意 宏"},
			shouldReject: []string{"冰心阵", "今天吃啥", "hello宏", ""},
		},
		{
			name:         "caret non-multiline",
			expr:         `^购买\s*(?<rest>.*)$`,
			wantStart:    true,
			shouldPass:   []string{"购买鱼饵"},
			shouldReject: []string{"我想购买鱼饵", ""},
		},
		{
			name:       "multiline caret stays conservative",
			expr:       `(?m)^购买`,
			wantStart:  false,
			shouldPass: []string{"第一行\n购买", "购买"},
		},
		{
			name:       "unanchored alternation stays conservative",
			expr:       `\Afoo|bar`,
			wantStart:  false,
			shouldPass: []string{"foo", "xxbar"},
		},
		{
			name:       "nullable pattern stays conservative",
			expr:       `.*`,
			wantStart:  false,
			wantEnd:    false,
			shouldPass: []string{"", "anything"},
		},
		{
			name:         "partial case-insensitive with uppercase category",
			expr:         `\A(?:(?i:a)|\p{Lu})`,
			wantStart:    true,
			shouldPass:   []string{"a", "A", "B"},
			shouldReject: []string{"b", "1"},
		},
		{
			name:       "one-armed conditional skips prefilter",
			expr:       `\A(?(?=a)a)`,
			wantStart:  false,
			wantEnd:    false,
			shouldPass: []string{"a", "b", ""},
		},
		{
			name:       "negated supplementary rune skips prefilter",
			expr:       `\A[^😀]`,
			wantStart:  false,
			wantEnd:    false,
			shouldPass: []string{"😁", "a"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cp, err := compilePattern(tc.expr, time.Second)
			if err != nil {
				t.Fatal(err)
			}
			if (cp.startChars != nil) != tc.wantStart || (cp.endChars != nil) != tc.wantEnd {
				t.Fatalf("预筛推导不符: start=%v(want %v) end=%v(want %v)", cp.startChars != nil, tc.wantStart, cp.endChars != nil, tc.wantEnd)
			}
			for _, s := range tc.shouldPass {
				empty := s == ""
				var first, last rune
				if !empty {
					rs := []rune(s)
					first, last = rs[0], rs[len(rs)-1]
				}
				if !cp.mayMatch(empty, first, last) {
					t.Errorf("输入 %q 被预筛误杀", s)
				}
			}
			for _, s := range tc.shouldReject {
				empty := s == ""
				var first, last rune
				if !empty {
					rs := []rune(s)
					first, last = rs[0], rs[len(rs)-1]
				}
				if cp.mayMatch(empty, first, last) {
					t.Errorf("输入 %q 未被预筛过滤", s)
				}
			}
		})
	}
}
