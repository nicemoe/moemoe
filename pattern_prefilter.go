package moemoe

import (
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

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
