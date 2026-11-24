package moemoe

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

var leadingCommandMention = regexp.MustCompile(`^<@!?[0-9A-Za-z]+>`)

type command struct {
	name    string
	handler func(context.Context, *GroupAtMessage, string) error
}

// OnCommand 注册群 @ 消息命令，name 是不含前缀的命令名，默认前缀为 /。
// handler 接收匹配用正文中去除首尾空白的参数原文，自行解析参数并调用 SendText 回复。
// 命令与普通事件回调独立执行，共用连接的取消、关闭等待和错误记录边界。
func (s *Server) OnCommand(name string, handler func(context.Context, *GroupAtMessage, string) error) error {
	return s.OnCommandWithAliases(name, nil, handler)
}

// OnCommandWithAliases 一次注册主命令及静态别名，handler 的语义同 OnCommand。
// 按 Python moemoe Registry.add 的规则，任一名称已占用或在本次列表中重复时，整次注册失败。
// 静态别名保持原字符串；包含空白或为空的别名不能被命令匹配触发。
func (s *Server) OnCommandWithAliases(name string, aliases []string, handler func(context.Context, *GroupAtMessage, string) error) error {
	if name == "" || strings.IndexFunc(name, isCommandSpace) >= 0 {
		return errors.New("命令名不能为空或包含空白")
	}
	if handler == nil {
		return errors.New("命令回调不能为空")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.connections == nil {
		return net.ErrClosed
	}
	cmd := &command{name: name, handler: handler}
	pending := make(map[string]*command, len(aliases)+1)
	for _, key := range append([]string{name}, aliases...) {
		if s.commands[key] != nil || pending[key] != nil {
			return fmt.Errorf("命令 %q 已注册", key)
		}
		pending[key] = cmd
	}
	if s.commands == nil {
		s.commands = make(map[string]*command)
		s.groupAtHandlers = append(s.groupAtHandlers, s.dispatchCommand)
	}
	for key, cmd := range pending {
		s.commands[key] = cmd
	}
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
		return nil, fmt.Errorf("命令 %q 未注册", name)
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
		slog.Warn("跳过命令别名", "command", cmd.name, "reason", warning)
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

// 匹配规则依据 Python moemoe 0.0.8 的 Event.text 与 Registry.parse，许可证见 LICENSE.moemoe。
func (s *Server) dispatchCommand(ctx context.Context, event *GroupAtMessage) error {
	text := event.Data.Content
	if id := event.Bot.OpenID; id != "" {
		text = strings.ReplaceAll(text, "<@"+id+">", "")
		text = strings.ReplaceAll(text, "<@!"+id+">", "")
	} else {
		text = leadingCommandMention.ReplaceAllString(strings.TrimLeftFunc(text, isCommandSpace), "")
	}
	text = strings.TrimFunc(text, isCommandSpace)
	if text == "" {
		return nil
	}
	s.mu.Lock()
	prefixes, nicknames := s.commandPrefixes, s.commandNicknames
	s.mu.Unlock()
	for _, nickname := range nicknames {
		if rest, ok := strings.CutPrefix(text, nickname); ok {
			text = strings.TrimFunc(strings.TrimLeft(rest, "，,:： "), isCommandSpace)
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
			args = strings.TrimFunc(body[index:], isCommandSpace)
		}
		s.mu.Lock()
		cmd := s.commands[name]
		s.mu.Unlock()
		if cmd == nil {
			continue
		}
		if err := cmd.handler(ctx, event, args); err != nil {
			return fmt.Errorf("执行命令 %q: %w", cmd.name, err)
		}
		return nil
	}
	return nil
}

func isCommandSpace(char rune) bool {
	// Python str.strip/split 还将 U+001C 至 U+001F 视为空白。
	return unicode.IsSpace(char) || (char >= '\x1c' && char <= '\x1f')
}
