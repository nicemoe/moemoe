package moemoe

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/dlclark/regexp2"
	"github.com/dlclark/regexp2/syntax"
)

// regexp2 v1.12.0 的全局 fastclock 闲置停表后，多协程并发调用 makeDeadline 可能让后续协程拿到停表前的旧 deadline 并触发假超时。
// 每次正则匹配前按间隔在互斥锁内预热一次空匹配，保证并发进入引擎前时钟已处于运行态。
const (
	regexpClockWarmupInterval = time.Second
	regexpClockProbeTimeout   = 2 * time.Second
)

var (
	regexpClockBase   = time.Now()
	regexpClockMu     sync.Mutex
	regexpClockWarmup atomic.Int64 // 自 regexpClockBase 起的单调纳秒数加 1；0 表示尚未预热
	regexpClockProbe  = func() *regexp2.Regexp {
		pattern := regexp2.MustCompile("", regexp2.None)
		pattern.MatchTimeout = regexpClockProbeTimeout
		return pattern
	}()
)

func ensureRegexpClock() {
	now := time.Since(regexpClockBase)
	if warmed := regexpClockWarmup.Load(); warmed > 0 && now-time.Duration(warmed-1) < regexpClockWarmupInterval {
		return
	}
	regexpClockMu.Lock()
	defer regexpClockMu.Unlock()
	now = time.Since(regexpClockBase)
	if warmed := regexpClockWarmup.Load(); warmed > 0 && now-time.Duration(warmed-1) < regexpClockWarmupInterval {
		return
	}
	_, _ = regexpClockProbe.MatchRunes(nil)
	regexpClockWarmup.Store(int64(time.Since(regexpClockBase)) + 1)
}

// ErrCommandNotFound 表示指定的命令名或别名未注册。
var ErrCommandNotFound = errors.New("命令未注册")

// PatternMatchError 保留正则引擎的运行错误，Pattern 是从 1 开始的正则序号。
// Error 隐去引擎错误中附带的输入正文；Unwrap 仍可取回完整原始原因。
type PatternMatchError struct {
	Command string
	Pattern int
	Err     error
}

// Error 返回命令、正则序号与不含输入正文的错误原因。
func (e *PatternMatchError) Error() string {
	if e.Err == nil {
		return fmt.Sprintf("匹配命令 %q 的第 %d 个正则失败", e.Command, e.Pattern)
	}
	// regexp2 v1.12.0 的超时错误会把整段输入放在此分隔符之后。
	reason, _, _ := strings.Cut(e.Err.Error(), " on input `")
	return fmt.Sprintf("匹配命令 %q 的第 %d 个正则: %s", e.Command, e.Pattern, reason)
}

// Unwrap 返回引擎原始错误，调用方应避免将其中附带的输入正文直接写入日志。
func (e *PatternMatchError) Unwrap() error { return e.Err }

// CommandInput 是一次命令调用的输入，不自动拆分参数。
// Raw 去除首尾空白：按名称触发时为命令之后的文本，正则触发时为整个匹配片段。
// Trigger 记录按名称或别名触发时的实际触发词（Invoke 时为传入的 name）；正则触发时为空串。
// Match 仅在正则触发时非 nil；直接使用 regexp2 的捕获组接口，索引单位为 rune。
type CommandInput struct {
	Raw     string
	Trigger string
	Match   *regexp2.Match
}

// Command 定义命令及其访问条件；使用 RegisterCommand 注册。
type Command struct {
	Name    string
	Aliases []string
	Handler func(context.Context, *MessageEvent, CommandInput) error
	// Patterns 使用 regexp2 默认语法，按列表顺序搜索正文；名称匹配始终优先。
	Patterns []string
	// PatternTimeout 是每个正则的匹配时限；配置 Patterns 时必须显式给出正的有限时长。
	// 引擎约每 100ms 检查超时，context 取消在本次搜索结束后生效。
	PatternTimeout time.Duration
	// ToMe 为 nil 时采用注册时的服务默认值，否则使用所指的值。
	ToMe *bool
	// Permission 为 nil 时不检查权限。
	Permission Permission
	// Denied 是权限不足时发送的原样文本；空字符串表示静默拒绝。
	Denied string
}

type compiledPattern struct {
	re         *regexp2.Regexp
	startChars *syntax.Prefix // 严格锚定开头（\A / ^ / \G）时的首字符集合；nil 表示无法预筛
	endChars   *syntax.Prefix // 严格锚定结尾（\z）时的尾字符集合；nil 表示无法预筛
}

func compilePattern(expression string, timeout time.Duration) (compiledPattern, error) {
	re, err := regexp2.Compile(expression, regexp2.None)
	if err != nil {
		return compiledPattern{}, err
	}
	re.MatchTimeout = timeout
	// regexp2 v1.12.0 的 syntax.getFirstCharsPrefix 对单分支条件组 (?(...)...) 存在漏标 nullable 的缺陷，保守跳过预筛。
	if strings.Contains(expression, "(?(") {
		return compiledPattern{re: re}, nil
	}
	var startChars, endChars *syntax.Prefix
	if tree, parseErr := syntax.Parse(expression, 0); parseErr == nil {
		if code, writeErr := syntax.Write(tree); writeErr == nil &&
			code.Anchors&(syntax.AnchorBeginning|syntax.AnchorStart) != 0 &&
			code.FcPrefix != nil && !hasHighNotOne(code) {
			startChars = code.FcPrefix
		}
	}
	if rtlTree, parseErr := syntax.Parse(expression, syntax.RightToLeft); parseErr == nil {
		if rtlCode, writeErr := syntax.Write(rtlTree); writeErr == nil &&
			rtlCode.Anchors&syntax.AnchorEnd != 0 &&
			rtlCode.FcPrefix != nil && !hasHighNotOne(rtlCode) {
			endChars = rtlCode.FcPrefix
		}
	}
	return compiledPattern{re: re, startChars: startChars, endChars: endChars}, nil
}

// hasHighNotOne 检测 regexp2 v1.12.0 中 Notone* 操作数 >= U+FFFF 时的范围截断缺陷（prefix.go:292）。
func hasHighNotOne(code *syntax.Code) bool {
	codes := code.Codes
	for i := 0; i < len(codes); {
		op := syntax.InstOp(codes[i]) & syntax.Mask
		switch op {
		case syntax.Notone:
			if i+1 < len(codes) && codes[i+1] >= 0xFFFF {
				return true
			}
			i += 2
		case syntax.Notonerep, syntax.Notoneloop, syntax.Notonelazy:
			if i+1 < len(codes) && codes[i+1] >= 0xFFFF {
				return true
			}
			i += 3
		case syntax.Onerep, syntax.Setrep, syntax.Oneloop, syntax.Setloop, syntax.Onelazy, syntax.Setlazy,
			syntax.Capturemark, syntax.Branchcount, syntax.Lazybranchcount:
			i += 3
		case syntax.One, syntax.Multi, syntax.Ref, syntax.Testref, syntax.Goto, syntax.Nullcount, syntax.Setcount,
			syntax.Lazybranch, syntax.Branchmark, syntax.Lazybranchmark, syntax.Prune, syntax.Set:
			i += 2
		default:
			i++
		}
	}
	return false
}

func (p compiledPattern) mayMatch(empty bool, firstRune, lastRune rune) bool {
	if empty {
		return p.startChars == nil && p.endChars == nil
	}
	return prefixAllows(p.startChars, firstRune) && prefixAllows(p.endChars, lastRune)
}

func prefixAllows(prefix *syntax.Prefix, r rune) bool {
	if prefix == nil {
		return true
	}
	// 局部 (?i) 与大小写敏感分支混用时，addLowercase 不会扩展类别或高码位范围，需同时检查原字符与小写字符。
	if prefix.CaseInsensitive {
		if lower := unicode.ToLower(r); lower != r && prefix.PrefixSet.CharIn(lower) {
			return true
		}
	}
	return prefix.PrefixSet.CharIn(r)
}

type command struct {
	name       string
	handler    func(context.Context, *MessageEvent, CommandInput) error
	patterns   []compiledPattern
	toMe       bool
	permission Permission
	denied     string
}

// OnCommand 注册消息命令，name 是不含前缀的命令名，默认前缀为 /。
// 使用服务的 ToMe 默认值，不限制群聊或私聊；独立访问条件通过 RegisterCommand 设置。
// handler 通过 input.Raw 读取参数原文，自行解析参数并调用 SendText 回复。
// 需要引号与转义解析时调用 ParseArgs(input.Raw)；完整自由文本可直接使用 input.Raw。
// 命令与普通事件回调独立执行，共用连接的取消、关闭等待和错误记录边界。
func (s *Server) OnCommand(name string, handler func(context.Context, *MessageEvent, CommandInput) error) error {
	return s.RegisterCommand(Command{Name: name, Handler: handler})
}

// OnCommandWithAliases 一次注册主命令及静态别名，handler 的语义同 OnCommand。
// 按 Python moemoe Registry.add 的规则，任一名称已占用或在本次列表中重复时，整次注册失败。
// 静态别名保持原字符串；包含空白或为空的别名不能从正文按名称触发，Invoke 仍可精确查找。
func (s *Server) OnCommandWithAliases(name string, aliases []string, handler func(context.Context, *MessageEvent, CommandInput) error) error {
	return s.RegisterCommand(Command{Name: name, Aliases: aliases, Handler: handler})
}

// RegisterCommand 一次注册主名、别名、正则及访问条件，名称冲突或正则无效时整次失败。
// 正则只在注册时编译，后续修改传入的结构、列表或 ToMe 指针不影响已注册命令。
// Handler 的参数和错误语义同 OnCommand；静态别名规则同 OnCommandWithAliases。
func (s *Server) RegisterCommand(config Command) error {
	if config.Name == "" || strings.IndexFunc(config.Name, isCommandSpace) >= 0 {
		return errors.New("命令名不能为空或包含空白")
	}
	if config.Handler == nil {
		return errors.New("命令回调不能为空")
	}
	if len(config.Patterns) > 0 && (config.PatternTimeout <= 0 || config.PatternTimeout == time.Duration(math.MaxInt64)) {
		return errors.New("配置正则时 PatternTimeout 必须为正的有限时长")
	}
	patterns := make([]compiledPattern, 0, len(config.Patterns))
	for index, expression := range config.Patterns {
		pattern, err := compilePattern(expression, config.PatternTimeout)
		if err != nil {
			return fmt.Errorf("编译命令 %q 的第 %d 个正则: %w", config.Name, index+1, err)
		}
		patterns = append(patterns, pattern)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.connections == nil {
		return net.ErrClosed
	}
	toMe := s.commandToMe
	if config.ToMe != nil {
		toMe = *config.ToMe
	}
	cmd := &command{
		name: config.Name, handler: config.Handler, toMe: toMe,
		permission: config.Permission, denied: config.Denied, patterns: patterns,
	}
	pending := make(map[string]*command, len(config.Aliases)+1)
	if s.commands[config.Name] != nil {
		return fmt.Errorf("命令 %q 已注册", config.Name)
	}
	pending[config.Name] = cmd
	for _, key := range config.Aliases {
		if s.commands[key] != nil || pending[key] != nil {
			return fmt.Errorf("命令 %q 已注册", key)
		}
		pending[key] = cmd
	}
	if s.commands == nil {
		s.commands = make(map[string]*command)
	}
	s.ensureCommandDispatcherLocked()
	maps.Copy(s.commands, pending)
	if !toMe {
		s.hasNonToMeCommand = true
	}
	if len(patterns) > 0 {
		next := make([]*command, len(s.patternCommands)+1)
		copy(next, s.patternCommands)
		next[len(s.patternCommands)] = cmd
		s.patternCommands = next
	}
	return nil
}

// OnUnmatchedMessage 注册命令未命中时的兜底消息回调（对齐 NoneBot1 的先命令、后自然语言流水线）。
// 仅当消息未被活跃会话消费且未命中可触发的已注册命令时，按注册顺序串行执行，首个返回错误的回调会中止后续兜底。
// 与 OnMessage（旁路监听，每条消息独立并发触发）互不影响。
func (s *Server) OnUnmatchedMessage(handler func(context.Context, *MessageEvent) error) error {
	if handler == nil {
		return errors.New("消息回调不能为空")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.connections == nil {
		return net.ErrClosed
	}
	s.ensureCommandDispatcherLocked()
	next := make([]func(context.Context, *MessageEvent) error, len(s.fallbackHandlers)+1)
	copy(next, s.fallbackHandlers)
	next[len(s.fallbackHandlers)] = handler
	s.fallbackHandlers = next
	return nil
}

func (s *Server) ensureCommandDispatcherLocked() {
	if s.commandDispatcherAdded {
		return
	}
	s.commandDispatcherAdded = true
	next := make([]messageHandler, len(s.messageHandlers)+1)
	copy(next, s.messageHandlers)
	next[len(s.messageHandlers)] = messageHandler{handle: s.dispatchCommand}
	s.messageHandlers = next
}

// SetCommandToMe 设置后续注册命令的 ToMe 默认值；新服务默认为 true，不改变已注册命令。
func (s *Server) SetCommandToMe(toMe bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.connections == nil {
		return net.ErrClosed
	}
	s.commandToMe = toMe
	return nil
}

// AliasCommand 为已注册的命令追加别名，name 也可以是该命令的已有别名。
// 返回实际新增的别名；同命令的重复别名跳过，空白或冲突的别名记录警告并跳过。
// 命令不存在或服务已关闭时返回错误。
func (s *Server) AliasCommand(name string, aliases ...string) ([]string, error) {
	s.mu.Lock()
	if s.connections == nil {
		s.mu.Unlock()
		return nil, net.ErrClosed
	}
	cmd := s.commands[name]
	if cmd == nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("命令 %q: %w", name, ErrCommandNotFound)
	}
	var added, warnings []string
	for _, alias := range aliases {
		if alias == "" || strings.IndexFunc(alias, isCommandSpace) >= 0 {
			warnings = append(warnings, fmt.Sprintf("别名 %q 为空或包含空白", alias))
			continue
		}
		if taken := s.commands[alias]; taken != nil {
			if taken != cmd {
				warnings = append(warnings, fmt.Sprintf("别名 %q 已属于命令 %q", alias, taken.name))
			}
			continue
		}
		s.commands[alias] = cmd
		added = append(added, alias)
	}
	s.mu.Unlock()
	for _, warning := range warnings {
		slog.Warn(fmt.Sprintf("[Command] Skipped alias for %s: %s", cmd.name, warning))
	}
	return added, nil
}

// SetCommandMatching 替换命令前缀与昵称列表，匹配顺序与列表顺序一致。
// 空字符串前缀允许无前缀命令；空前缀列表禁用按名称匹配。昵称先于前缀移除。
// 新服务默认使用前缀 / 且无昵称；传入列表会被复制。
func (s *Server) SetCommandMatching(prefixes, nicknames []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.connections == nil {
		return net.ErrClosed
	}
	s.commandPrefixes = slices.Clone(prefixes)
	s.commandNicknames = slices.Clone(nicknames)
	return nil
}

// CommandName 按精确名称或别名只读查询已注册命令的主命令名；未注册或服务已关闭时返回空串。
func (s *Server) CommandName(name string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.connections == nil {
		return ""
	}
	if cmd := s.commands[name]; cmd != nil {
		return cmd.name
	}
	return ""
}

// MatchCommand 只匹配正文并返回主命令名及输入，不检查权限或执行回调；未匹配时名称为空。
// 消息回调中传入 event.Text()；名称和别名优先，其次按命令注册及 Patterns 列表顺序搜索。
func (s *Server) MatchCommand(ctx context.Context, text string) (string, CommandInput, error) {
	cmd, input, err := s.matchCommand(ctx, text)
	if err != nil || cmd == nil {
		return "", CommandInput{}, err
	}
	return cmd.name, input, nil
}

// Invoke 按精确名称或别名同步调用命令，执行相同的 ToMe 和权限检查。
// text 只去除首尾空白，不移除前缀或提及，不尝试正则，传给回调的 Match 为 nil。
// 调用方负责传入当前操作的 ctx；在消息回调中使用其 ctx，复用该回调的连接生命周期和错误边界。
// 未注册时返回 ErrCommandNotFound；回调自行回复，返回错误交给调用方处理，不在此重复记录。
func (s *Server) Invoke(ctx context.Context, event *MessageEvent, name, text string) error {
	if event == nil {
		return errors.New("调用命令时消息事件不能为空")
	}
	s.mu.RLock()
	cmd := s.commands[name]
	s.mu.RUnlock()
	if cmd == nil {
		return fmt.Errorf("调用命令 %q: %w", name, ErrCommandNotFound)
	}
	return s.executeCommand(ctx, event, cmd, CommandInput{Raw: strings.TrimFunc(text, isCommandSpace), Trigger: name})
}

func (s *Server) dispatchCommand(ctx context.Context, event *MessageEvent) error {
	s.mu.RLock()
	hasCommands := len(s.commands) > 0
	hasNonToMe := s.hasNonToMeCommand
	fallbacks := s.fallbackHandlers
	s.mu.RUnlock()

	if hasCommands && (!event.IsGroup() || event.ToMe() || hasNonToMe) {
		cmd, input, err := s.matchCommand(ctx, event.Text())
		if err != nil {
			return err
		}
		if cmd != nil && (!cmd.toMe || !event.IsGroup() || event.ToMe()) {
			logInfo(func() string {
				return fmt.Sprintf("[Bot %s] Message %s matched command %s", event.Bot.ID, eventLogID(event), cmd.name)
			})
			return s.executeCommand(ctx, event, cmd, input)
		}
	}
	for _, fallback := range fallbacks {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := fallback(ctx, event); err != nil {
			return err
		}
	}
	return nil
}

// 匹配规则依据 Python moemoe 0.0.8 的 Registry.parse，许可证见 LICENSE.moemoe。
func (s *Server) matchCommand(ctx context.Context, text string) (*command, CommandInput, error) {
	if err := ctx.Err(); err != nil {
		return nil, CommandInput{}, err
	}
	text = strings.TrimFunc(text, isCommandSpace)
	if text == "" {
		return nil, CommandInput{}, nil
	}
	s.mu.RLock()
	prefixes, nicknames, commands := s.commandPrefixes, s.commandNicknames, s.patternCommands
	for _, nickname := range nicknames {
		if rest, ok := strings.CutPrefix(text, nickname); ok {
			text = strings.TrimLeftFunc(strings.TrimLeft(rest, "，,:："), isCommandSpace)
			break
		}
	}
	for _, prefix := range prefixes {
		body, ok := strings.CutPrefix(text, prefix)
		if !ok {
			continue
		}
		body = strings.TrimLeftFunc(body, isCommandSpace)
		if body == "" {
			continue
		}
		name, args := body, ""
		if index := strings.IndexFunc(body, isCommandSpace); index >= 0 {
			name = body[:index]
			args = strings.TrimLeftFunc(body[index:], isCommandSpace)
		}
		if cmd := s.commands[name]; cmd != nil {
			s.mu.RUnlock()
			return cmd, CommandInput{Raw: args, Trigger: name}, nil
		}
	}
	s.mu.RUnlock()
	if len(commands) == 0 {
		return nil, CommandInput{}, nil
	}
	textEmpty := text == ""
	var firstRune, lastRune rune
	if !textEmpty {
		firstRune, _ = utf8.DecodeRuneInString(text)
		lastRune, _ = utf8.DecodeLastRuneInString(text)
	}
	var runes []rune
	for _, cmd := range commands {
		for index, pattern := range cmd.patterns {
			if !pattern.mayMatch(textEmpty, firstRune, lastRune) {
				continue
			}
			if err := ctx.Err(); err != nil {
				return nil, CommandInput{}, err
			}
			if runes == nil {
				ensureRegexpClock()
				runes = []rune(text)
			}
			match, err := pattern.re.FindRunesMatch(runes)
			if err == nil && match == nil {
				continue
			}
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, CommandInput{}, ctxErr
			}
			if err != nil {
				return nil, CommandInput{}, &PatternMatchError{Command: cmd.name, Pattern: index + 1, Err: err}
			}
			return cmd, CommandInput{Raw: strings.TrimFunc(match.String(), isCommandSpace), Match: match}, nil
		}
	}
	return nil, CommandInput{}, nil
}

func (s *Server) executeCommand(ctx context.Context, event *MessageEvent, cmd *command, input CommandInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if cmd.toMe && event.IsGroup() && !event.ToMe() {
		return nil
	}
	if cmd.permission != nil {
		s.mu.RLock()
		superusers := slices.Clone(s.superusers)
		s.mu.RUnlock()
		if !cmd.permission(event, superusers) {
			if cmd.denied != "" {
				if _, err := event.SendText(ctx, cmd.denied); err != nil {
					return fmt.Errorf("发送命令 %q 的权限拒绝回复: %w", cmd.name, err)
				}
			}
			return nil
		}
	}
	if err := cmd.handler(ctx, event, input); err != nil {
		return fmt.Errorf("执行命令 %q: %w", cmd.name, err)
	}
	return nil
}

func isCommandSpace(char rune) bool {
	// Python str.strip/split 还将 U+001C 至 U+001F 视为空白。
	return unicode.IsSpace(char) || (char >= '\x1c' && char <= '\x1f')
}
