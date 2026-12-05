package moemoe

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
)

const (
	logReset  = "\x1b[0m"
	logBold   = "\x1b[1m"
	logGreen  = "\x1b[32m"
	logCyan   = "\x1b[36m"
	logYellow = "\x1b[33m"
	logRed    = "\x1b[31m"
)

// SetupLogging 配置默认 slog 使用 moemoe 统一格式输出；w 为 nil 时输出到标准错误。
// 输出到交互式终端且未设置 NO_COLOR 时自动启用 ANSI 彩色（Windows 下自动开启虚拟终端处理）。
func SetupLogging(w io.Writer, level slog.Level) {
	slog.SetDefault(slog.New(NewLogHandler(w, &slog.HandlerOptions{Level: level})))
}

// NewLogHandler 返回按 "[YYYY-MM-DD HH:MM:SS.SSS] [moemoe] [LEVEL] <message>" 格式输出日志的 slog.Handler。
// w 为 nil 时输出到标准错误；opts 为 nil 时默认记录 INFO 及以上级别，支持 Level、AddSource 与 ReplaceAttr。
// w 为交互式终端且未设置 NO_COLOR 时自动启用彩色输出。
func NewLogHandler(w io.Writer, opts *slog.HandlerOptions) slog.Handler {
	if w == nil {
		w = os.Stderr
	}
	color := false
	if os.Getenv("NO_COLOR") == "" {
		if file, ok := w.(*os.File); ok {
			color = enableConsoleColor(file)
		}
	}
	return newLogHandler(w, opts, color)
}

func newLogHandler(w io.Writer, opts *slog.HandlerOptions, color bool) *logHandler {
	level := slog.Leveler(slog.LevelInfo)
	var addSource bool
	var replaceAttr func([]string, slog.Attr) slog.Attr
	if opts != nil {
		if opts.Level != nil {
			level = opts.Level
		}
		addSource = opts.AddSource
		replaceAttr = opts.ReplaceAttr
	}
	return &logHandler{
		w:           w,
		mu:          new(sync.Mutex),
		level:       level,
		addSource:   addSource,
		replaceAttr: replaceAttr,
		color:       color,
	}
}

type prefixedAttr struct {
	groups []string
	attr   slog.Attr
}

type logHandler struct {
	w           io.Writer
	mu          *sync.Mutex
	level       slog.Leveler
	addSource   bool
	replaceAttr func([]string, slog.Attr) slog.Attr
	color       bool
	groups      []string
	attrs       []prefixedAttr
}

func (h *logHandler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= h.level.Level()
}

func (h *logHandler) Handle(_ context.Context, r slog.Record) error {
	var b strings.Builder
	b.Grow(160)
	if !r.Time.IsZero() {
		writeLogPart(&b, h.color, logGreen, r.Time.Format("2006-01-02 15:04:05.000"))
		b.WriteByte(' ')
	}
	writeLogPart(&b, h.color, logYellow, "moemoe")
	b.WriteByte(' ')
	writeLogPart(&b, h.color, logLevelColor(r.Level), r.Level.String())
	b.WriteByte(' ')

	msg := r.Message
	if tag, rest, ok := splitLogComponent(msg); ok {
		writeLogPart(&b, h.color, logGreen, tag)
		b.WriteByte(' ')
		msg = rest
	}
	b.WriteString(msg)

	if h.addSource && r.PC != 0 {
		fs := runtime.CallersFrames([]uintptr{r.PC})
		f, _ := fs.Next()
		if f.File != "" {
			src := slog.Any(slog.SourceKey, &slog.Source{
				Function: f.Function,
				File:     f.File,
				Line:     f.Line,
			})
			h.appendAttr(&b, nil, src)
		}
	}
	for _, item := range h.attrs {
		h.appendAttr(&b, item.groups, item.attr)
	}
	r.Attrs(func(attr slog.Attr) bool {
		h.appendAttr(&b, h.groups, attr)
		return true
	})
	b.WriteByte('\n')

	h.mu.Lock()
	defer h.mu.Unlock()
	_, err := io.WriteString(h.w, b.String())
	return err
}

func (h *logHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(attrs) == 0 {
		return h
	}
	copied := *h
	copied.attrs = slices.Clone(h.attrs)
	groups := slices.Clone(h.groups)
	for _, attr := range attrs {
		copied.attrs = append(copied.attrs, prefixedAttr{groups: groups, attr: attr})
	}
	return &copied
}

func (h *logHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	copied := *h
	copied.groups = append(slices.Clone(h.groups), name)
	return &copied
}

func logLevelColor(level slog.Level) string {
	switch {
	case level >= slog.LevelError:
		return logRed + logBold
	case level >= slog.LevelWarn:
		return logYellow + logBold
	case level < slog.LevelInfo:
		return logCyan
	default:
		return logBold
	}
}

func writeLogPart(b *strings.Builder, colored bool, color, value string) {
	if colored {
		b.WriteString(color)
	}
	b.WriteByte('[')
	b.WriteString(value)
	b.WriteByte(']')
	if colored {
		b.WriteString(logReset)
	}
}

func splitLogComponent(msg string) (tag, rest string, ok bool) {
	if len(msg) < 4 || msg[0] != '[' {
		return "", msg, false
	}
	end := strings.IndexByte(msg, ']')
	if end <= 1 || end+1 >= len(msg) || msg[end+1] != ' ' {
		return "", msg, false
	}
	return msg[1:end], msg[end+2:], true
}

func (h *logHandler) appendAttr(b *strings.Builder, groups []string, attr slog.Attr) {
	attr.Value = attr.Value.Resolve()
	if h.replaceAttr != nil && attr.Value.Kind() != slog.KindGroup {
		attr = h.replaceAttr(groups, attr)
		attr.Value = attr.Value.Resolve()
	}
	if attr.Equal(slog.Attr{}) {
		return
	}
	if attr.Value.Kind() == slog.KindGroup {
		nextGroups := groups
		if attr.Key != "" {
			nextGroups = append(slices.Clone(groups), attr.Key)
		}
		for _, child := range attr.Value.Group() {
			h.appendAttr(b, nextGroups, child)
		}
		return
	}
	b.WriteByte(' ')
	for _, g := range groups {
		b.WriteString(g)
		b.WriteByte('.')
	}
	b.WriteString(attr.Key)
	b.WriteByte('=')
	text := attr.Value.String()
	if text == "" || strings.ContainsAny(text, " \t\r\n\"=") {
		b.WriteString(strconv.Quote(text))
	} else {
		b.WriteString(text)
	}
}

func logInfo(build func() string) {
	logger := slog.Default()
	if !logger.Enabled(context.Background(), slog.LevelInfo) {
		return
	}
	logger.Info(build())
}

// messageLogID 将消息 ID 哈希为 8 位定长纯数字摘要（FNV-1a 64-bit），空 ID 保持为空。
func messageLogID(id string) string {
	if id == "" {
		return ""
	}
	const (
		offset64 = uint64(14695981039346656037)
		prime64  = uint64(1099511628211)
	)
	h := offset64
	for i := 0; i < len(id); i++ {
		h ^= uint64(id[i])
		h *= prime64
	}
	v := h % 100_000_000
	var buf [8]byte
	for i := 7; i >= 0; i-- {
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[:])
}

func eventLogID(event *MessageEvent) string {
	return messageLogID(cmp.Or(event.Data.ID, event.ID))
}

var logLabelReplacer = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ")

func sanitizeLogLabel(s string) string {
	if !strings.ContainsAny(s, "\r\n") {
		return s
	}
	return logLabelReplacer.Replace(s)
}

func formatMessageLog(event *MessageEvent) string {
	var sender strings.Builder
	if event.IsGroup() {
		if name := sanitizeLogLabel(cmp.Or(event.Data.Author.MemberNickname, event.Data.Author.Nickname)); name != "" {
			sender.WriteString(name)
		}
		sender.WriteByte('[')
		sender.WriteString(event.UserOpenID())
		sender.WriteString("]@")
		if groupName := sanitizeLogLabel(event.Data.GroupName); groupName != "" {
			sender.WriteString(groupName)
		}
		sender.WriteByte('[')
		sender.WriteString(event.Data.GroupOpenID)
		sender.WriteByte(']')
	} else {
		if name := sanitizeLogLabel(cmp.Or(event.Data.Author.Nickname, event.Data.Author.MemberNickname)); name != "" {
			sender.WriteString(name)
		}
		sender.WriteByte('[')
		sender.WriteString(event.UserOpenID())
		sender.WriteByte(']')
	}
	return fmt.Sprintf("[Bot %s] Message %s %s: %s", event.Bot.ID, eventLogID(event), sender.String(), event.Data.Content)
}
