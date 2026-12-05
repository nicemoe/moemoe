# moemoe

面向 [`robot`](https://github.com/nicemoe/robot) 协议端的轻量级 Go QQ 机器人应用端框架。

单包设计（`package moemoe`），仅依赖标准库、`github.com/coder/websocket` 与 `github.com/dlclark/regexp2`，不包含具体业务逻辑、数据库或浏览器截图依赖。

- **协议端**：[`github.com/nicemoe/robot`](https://github.com/nicemoe/robot)
- **Go 版本**：Go 1.23+
- **许可证**：[MIT](LICENSE)

---

## 核心特性

- **标准 HTTP 接入**：`Server` 实现 `http.Handler`，可直接挂载至 `net/http` 并统一控制优雅关闭。
- **多机器人连接与回执隔离**：按 `X-Bot-Id` 托管多条 WebSocket 连接，单连接独立读取循环，基于 `echo` 关联并发调用与回执，断线自动清理。
- **清晰的消息流水线**：旁路监听并发运行；主链路严格按「活跃会话 → 命令/正则 → 未匹配兜底」顺序分发。
- **命令、正则与参数**：支持主名/别名/前缀/昵称、`ToMe`（自动排除 `@全体成员`）、带超时保护与自动首尾预筛的 `regexp2` 正则，以及引号感知参数解析 `ParseArgs`。
- **权限、会话与消息**：内置可组合权限谓词（`And`/`Or`/`Not`）、支持超时与排队的多轮会话（`Capture`/`PromptText`），支持 `Text`/`At`/`Image`/`Markdown` 组合发送与群主动推送。
- **任务、定时与日志**：提供应用级/连接级后台任务（`StartTask`/`StartBotTask`）、周/时/分定时计划（`Schedule`）与 `slog` 彩色日志处理器。

---

## 安装

```bash
go get github.com/nicemoe/moemoe@v0.1.1
```

---

## 快速开始

完整可运行示例见 [examples/echo/main.go](examples/echo/main.go)：

```go
package main

import (
	"context"
	"errors"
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

	// 1. 注册带别名与权限的命令
	_ = bot.RegisterCommand(moemoe.Command{
		Name:       "ping",
		Aliases:    []string{"测活"},
		Permission: moemoe.Group,
		Denied:     "仅支持群聊使用",
		Handler: func(ctx context.Context, ev *moemoe.MessageEvent, in moemoe.CommandInput) error {
			args, err := moemoe.ParseArgs(in.Raw)
			if err != nil {
				_, sendErr := ev.SendText(ctx, "参数格式错误："+err.Error())
				return sendErr
			}
			reply := "pong"
			if rest := args.Rest(0); rest != "" {
				reply += ": " + rest
			}
			_, err = ev.SendText(ctx, reply)
			return err
		},
	})

	// 2. 注册多轮交互会话
	_ = bot.OnCommand("ask", func(ctx context.Context, ev *moemoe.MessageEvent, _ moemoe.CommandInput) error {
		ans, err := ev.PromptText(ctx, "请输入你的名字（30秒内有效）：", "user", 30*time.Second, nil)
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				_, sendErr := ev.SendText(ctx, "已超时取消")
				return sendErr
			}
			return err
		}
		_, err = ans.SendText(ctx, "你好，"+ans.Text())
		return err
	})

	// 3. 命令未命中时的兜底回调（如自然语言对话）
	_ = bot.OnUnmatchedMessage(func(ctx context.Context, ev *moemoe.MessageEvent) error {
		if !ev.ToMe() {
			return nil
		}
		_, err := ev.SendText(ctx, "收到："+ev.Text())
		return err
	})

	mux := http.NewServeMux()
	mux.Handle("/ws", bot)
	srv := &http.Server{Addr: ":8080", Handler: mux, ReadHeaderTimeout: 10 * time.Second}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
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

---

## 消息分发流水线

收到群聊或私聊消息（`GROUP_AT_MESSAGE_CREATE` / `GROUP_MESSAGE_CREATE` / `C2C_MESSAGE_CREATE`）后：

```text
收到消息
  ├─▶ 旁路监听（并发）：OnMessage / OnGroupAtMessage（不阻塞主链路）
  └─▶ 主分发链路：
        1. 活跃 Session（匹配则消费并结束）
        2. 命令匹配（名称/别名优先 → 正则匹配 → ToMe 与权限校验 → Handler）
        3. 未匹配兜底（按注册顺序串行执行 OnUnmatchedMessage）
```

非消息通知事件（如 `GROUP_ADD_ROBOT`、`GROUP_JOIN_REQUEST`、`GROUP_MEMBER_ADD`）通过 `OnEvent` 独立分发。

---

## API 速查

| 模块 | 主要接口 |
|---|---|
| 服务与连接 | `NewServer`、`(*Server).ServeHTTP`、`(*Server).Close`、`Bot`、`Bots` |
| 协议调用 | `(*Server).Call`、`(*MessageEvent).Call`、`(*Event).Call`、`Call`、`Result`、`CallError` |
| 事件监听 | `OnMessage`、`OnGroupAtMessage`、`OnUnmatchedMessage`、`OnEvent`、`SetAllowBotMessages` |
| 命令与匹配 | `RegisterCommand`、`OnCommand`、`OnCommandWithAliases`、`AliasCommand`、`SetCommandMatching`、`SetCommandToMe`、`MatchCommand`、`CommandName`、`Invoke` |
| 参数与权限 | `ParseArgs`、`Args.Get`、`Args.Rest`、`Permission`（`Everybody`/`Nobody`/`Group`/`Private`/`GroupOwner`/`GroupAdmin`/`Superuser`）、`SetSuperusers` |
| 交互会话 | `(*MessageEvent).Capture`、`(*MessageEvent).PromptText`、`(*Session).Wait`、`(*Session).Close` |
| 消息发送 | `SendText`、`SendImage`、`SendMarkdown`、`Send`、`(*Server).SendGroup`、`Text`/`At`/`Image`/`Markdown` |
| 任务与定时 | `StartTask`、`StartBotTask`、`(*MessageEvent).StartTask`、`(*Event).StartTask`、`Schedule` |
| 日志 | `SetupLogging`、`NewLogHandler` |

---

## 协议约定

`moemoe` 作为应用端接收 [`robot`](https://github.com/nicemoe/robot) 发起的反向 WebSocket 连接：

| 项目 | 说明 |
|---|---|
| 握手头 | `X-Bot-Id: <botID>`、`Authorization: Bearer <accessToken>`（令牌留空时不校验） |
| 上行帧（robot → moemoe） | `ready`（连接就绪）、`event`（QQ 事件）、`result`（调用回执） |
| 下行帧（moemoe → robot） | `call`（含 `echo`、`method`、`path`、`body`、`passive`） |

---

## 开发与测试

```bash
go test -race ./...
go vet ./...
```

---

## 许可证

本项目采用 [MIT License](LICENSE)。正则依赖 [`github.com/dlclark/regexp2`](https://github.com/dlclark/regexp2) 的许可证副本见 [LICENSE.regexp2](LICENSE.regexp2)。
