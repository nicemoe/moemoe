# moemoe

面向 [`robot`](https://github.com/nicemoe/robot) WebSocket JSON 协议的轻量级 Go QQ 机器人应用端框架。

设计克制、单包导出（`package moemoe`）、仅依赖标准库与 `github.com/coder/websocket`、`github.com/dlclark/regexp2`，不包含具体业务规则、数据库或浏览器截图依赖。

## 特性

- **标准 HTTP 接入**：`Server` 实现 `http.Handler`，可直接挂载到 `net/http` 路由并统一控制优雅关闭。
- **多机器人连接与回执隔离**：按 `X-Bot-Id` 管理多条机器人连接，单连接独立读取循环，基于 `echo` 关联并发调用与回执，支持连接替换与断线清理。
- **三阶段消息流水线**：按「活跃会话 → 命令匹配 → 未匹配兜底（`OnUnmatchedMessage`）」分发，同时支持旁路监听（`OnMessage` / `OnGroupAtMessage`）与通用通知事件（`OnEvent`）。
- **命令与正则匹配**：支持主名、静态/动态别名、前缀、昵称、`ToMe` 控制、同步 `Invoke`、只读 `MatchCommand`、带超时保护的 `regexp2` 正则匹配及自动首尾字符预筛。
- **引号感知参数解析**：`ParseArgs` 兼容单双引号与转义，未闭合引号或不完整转义明确返回错误。
- **组合权限谓词**：内置 `Everybody`、`Nobody`、`Group`、`Private`、`GroupOwner`、`GroupAdmin`、`Superuser`，支持 `And` / `Or` / `Not` 短路组合。
- **多轮交互会话**：支持 `user` / `scene` 作用域的 `Capture` 与 `PromptText`，支持每次等待独立超时、排队保留与断线自动唤醒。
- **组合消息与主动发送**：支持 `Text`、`At`、`Image`（自动 URL 转存）、`Markdown` 组合发送，以及群主动推送 `SendGroup`。
- **托管后台任务与定时计划**：提供应用级任务 `StartTask`、连接级任务 `StartBotTask` / `event.StartTask` 与按周/时/分调度的 `Schedule`，随连接或服务生命周期统一取消并等待退出。
- **统一结构化日志**：内置基于 `log/slog` 的终端彩色日志处理器 `SetupLogging` / `NewLogHandler`。

## 环境要求

- Go 1.23+

## 安装

```bash
go get github.com/nicemoe/moemoe
```

## 快速开始

完整可编译示例见 [examples/echo/main.go](examples/echo/main.go)：

```go
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/nicemoe/moemoe"
)

func main() {
	moemoe.SetupLogging(os.Stderr, slog.LevelInfo)

	bot := moemoe.NewServer(os.Getenv("ROBOT_TOKEN"))
	_ = bot.SetCommandMatching([]string{"/", ""}, []string{"萌萌"})
	_ = bot.SetCommandToMe(false)

	// 注册带别名与权限的命令
	_ = bot.RegisterCommand(moemoe.Command{
		Name:       "ping",
		Aliases:    []string{"测活"},
		Permission: moemoe.Group,
		Denied:     "仅支持群聊使用",
		Handler: func(ctx context.Context, event *moemoe.MessageEvent, input moemoe.CommandInput) error {
			args, err := moemoe.ParseArgs(input.Raw)
			if err != nil {
				_, sendErr := event.SendText(ctx, "参数格式错误："+err.Error())
				return sendErr
			}
			reply := "pong"
			if rest := args.Rest(0); rest != "" {
				reply = fmt.Sprintf("pong: %s", rest)
			}
			_, err = event.SendText(ctx, reply)
			return err
		},
	})

	// 注册多轮交互命令
	_ = bot.OnCommand("ask", func(ctx context.Context, event *moemoe.MessageEvent, _ moemoe.CommandInput) error {
		reply, err := event.PromptText(ctx, "请输入你的名字（30秒内有效）：", "user", 30*time.Second, nil)
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				_, sendErr := event.SendText(ctx, "已超时取消")
				return sendErr
			}
			return err
		}
		_, err = reply.SendText(ctx, "你好，"+reply.Text())
		return err
	})

	// 命令未命中时的兜底回调（例如自然语言对话）
	_ = bot.OnUnmatchedMessage(func(ctx context.Context, event *moemoe.MessageEvent) error {
		if !event.ToMe() {
			return nil
		}
		_, err := event.SendText(ctx, "收到："+event.Text())
		return err
	})

	mux := http.NewServeMux()
	mux.Handle("/ws", bot)

	srv := &http.Server{
		Addr:              ":8080",
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		slog.Info("moemoe server listening", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("http server failed", "err", err)
			stop()
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	_ = bot.Close()
}
```

## 消息分发顺序

收到一条 `GROUP_AT_MESSAGE_CREATE`、`GROUP_MESSAGE_CREATE` 或 `C2C_MESSAGE_CREATE` 消息后：

1. **旁路监听（并发）**：已注册的 `OnMessage` / `OnGroupAtMessage` 独立并发触发，互不阻塞，也不受会话或命令消费影响（适合群成员记录、日志统计等旁路逻辑）。
2. **活跃会话（优先消费）**：若当前连接、场景与用户存在匹配的活跃 `Session`，消息投递给该会话并结束本次命令分发。
3. **命令匹配**：先按昵称/前缀匹配命令主名与别名，未命中时再按注册顺序匹配 `Patterns` 正则；命中后执行 `ToMe` 与 `Permission` 检查并调用 `Handler`。
4. **未匹配兜底（串行）**：未被会话消费且未命中可触发命令时，按注册顺序串行执行 `OnUnmatchedMessage`，首个返回错误的回调会中止后续兜底。

非消息通知事件（如 `GROUP_ADD_ROBOT`、`GROUP_JOIN_REQUEST`、`GROUP_MEMBER_ADD`）通过 `OnEvent` 独立分发。

## 核心能力速查

| 能力 | 主要接口 |
|---|---|
| 服务与连接 | `NewServer`、`(*Server).ServeHTTP`、`(*Server).Close`、`(*Server).Bot`、`(*Server).Bots` |
| 协议调用 | `(*Server).Call`、`(*MessageEvent).Call`、`(*Event).Call`、`Call`、`Result`、`CallError` |
| 事件监听 | `OnMessage`、`OnGroupAtMessage`、`OnUnmatchedMessage`、`OnEvent`、`SetAllowBotMessages` |
| 命令与匹配 | `RegisterCommand`、`OnCommand`、`OnCommandWithAliases`、`AliasCommand`、`SetCommandMatching`、`SetCommandToMe`、`MatchCommand`、`CommandName`、`Invoke` |
| 参数与权限 | `ParseArgs`、`Args.Get`、`Args.Rest`、`Permission`、`SetSuperusers` |
| 交互会话 | `(*MessageEvent).Capture`、`(*MessageEvent).PromptText`、`(*Session).Wait`、`(*Session).Close` |
| 消息发送 | `SendText`、`SendImage`、`SendMarkdown`、`Send`、`(*Server).SendGroup`、`Text`/`At`/`Image`/`Markdown` |
| 任务与定时 | `StartTask`、`StartBotTask`、`(*MessageEvent).StartTask`、`(*Event).StartTask`、`Schedule` |
| 日志 | `SetupLogging`、`NewLogHandler` |

## 协议说明

`moemoe` 作为应用端接入 [`robot`](https://github.com/nicemoe/robot) 协议端发起的 WebSocket 连接：

- 鉴权请求头：`Authorization: Bearer <accessToken>`（`accessToken` 为空时不校验）与 `X-Bot-Id: <botID>`
- 上行帧：`ready`、`event`、`result`
- 下行帧：`call`（携带 `echo`、`method`、`path`、`body`、`passive`）

## 开发与测试

```bash
go test -race ./...
go vet ./...
```

## 许可证

本项目采用 [MIT License](LICENSE)。

正则引擎依赖 [`github.com/dlclark/regexp2`](https://github.com/dlclark/regexp2)，其许可证副本保留在 [LICENSE.regexp2](LICENSE.regexp2)。
