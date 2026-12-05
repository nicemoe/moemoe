// Package moemoe 提供面向 robot WebSocket JSON 协议的 Go QQ 机器人应用端框架。
//
// 核心能力涵盖多机器人 WebSocket 连接托管、带 echo 关联的协议请求与回执、
// 群聊与私聊消息及通知事件分发、命令与正则匹配（含首尾字符预筛）、引号感知的参数解析、
// 组合权限谓词、交互式多轮会话、组合消息发送、连接级/应用级后台任务与定时计划。
//
// Server 实现了 http.Handler，可按标准 net/http 方式挂载路由并统一管理优雅关闭。
package moemoe
