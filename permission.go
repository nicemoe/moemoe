package moemoe

import (
	"net"
	"slices"
)

// Permission 同步判断事件是否有权执行命令，superusers 是本次检查的超级用户列表副本。
// 自定义谓词应快速返回；panic 由消息回调边界记录并终止本次命令。
// 规则依据 Python moemoe 0.0.8 的 permission.py，许可证见 LICENSE.moemoe。
type Permission func(event *MessageEvent, superusers []string) bool

// And 组合两项权限，左侧未通过时不执行右侧。
func (p Permission) And(other Permission) Permission {
	return func(event *MessageEvent, superusers []string) bool {
		return p(event, superusers) && other(event, superusers)
	}
}

// Or 组合两项权限，左侧通过时不执行右侧。
func (p Permission) Or(other Permission) Permission {
	return func(event *MessageEvent, superusers []string) bool {
		return p(event, superusers) || other(event, superusers)
	}
}

// Not 取反当前权限的判断结果。
func (p Permission) Not() Permission {
	return func(event *MessageEvent, superusers []string) bool {
		return !p(event, superusers)
	}
}

var (
	// Everybody 允许所有事件。
	Everybody Permission = func(*MessageEvent, []string) bool { return true }
	// Nobody 拒绝所有事件。
	Nobody Permission = func(*MessageEvent, []string) bool { return false }
	// Group 仅允许群聊场景。
	Group Permission = func(event *MessageEvent, _ []string) bool { return event.IsGroup() }
	// Private 仅允许私聊场景。
	Private Permission = func(event *MessageEvent, _ []string) bool { return !event.IsGroup() }
	// GroupOwner 只接受 member_role 为 owner 的事件。
	GroupOwner Permission = func(event *MessageEvent, _ []string) bool { return event.Role() == "owner" }
	// GroupAdmin 接受 member_role 为 owner 或 admin 的事件。
	GroupAdmin Permission = func(event *MessageEvent, _ []string) bool {
		return event.Role() == "owner" || event.Role() == "admin"
	}
	// Superuser 按 UserOpenID 精确匹配调用方提供的超级用户列表。
	Superuser Permission = func(event *MessageEvent, superusers []string) bool {
		return slices.Contains(superusers, event.UserOpenID())
	}
)

// SetSuperusers 替换超级用户列表，影响后续权限检查；新服务默认为空列表。
// 传入列表会被复制，框架不读取业务管理员配置或数据库。
func (s *Server) SetSuperusers(users []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.connections == nil {
		return net.ErrClosed
	}
	s.superusers = slices.Clone(users)
	return nil
}
