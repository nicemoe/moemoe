# moemoe（Go）会话交接

更新时间：2026-11-25（Asia/Shanghai）。

## 1. 从哪里继续

项目目录：`D:/萌萌/GoBot`。先阅读该目录的 `AGENTS.md`，再阅读本文件。

当前库名、Go 模块名和包名统一为 `moemoe`。文中引用的 Python `moemoe 0.0.8` 是迁移参考实现，正式 Go 仓库导入路径仍待确定。

2026-11-25 统一改名后，`gofmt -l .` 无输出，`go test -timeout=30s ./...`、`go vet ./...`、`go mod verify` 通过，`go list` 确认根包为 `moemoe`。19 个 Go 文件与改名前副本核对，仅名称和来源注释调整；未改动运行逻辑。本次未重复竞态检测，既有工具链限制见第 18 节。

用户已同意按第 7 节开始分步迁移。当前完成第 1 至 7 步、第 8.1 步「别名和昵称」、第 9 步群 @ 消息会话，以及第 10 步 seasun `UID` 命令的独立调用方示例与本地对照验收。用户要求第十步后继续逐文件对照铁律自查，本轮已完成并修复会话取消时断线原因丢失的问题。8.2 参数解析、8.3 通用权限及 8.4 正则与 `invoke` 仍待迁移。接入方式、验证结果和范围见第 8 至 18 节；原 Python seasun 未修改、未切换部署。

当前项目文件

- `AGENTS.md`：适用于 moemoe 的 10 部分项目铁律，包含“该重构就重构，不修修补补”。
- `HANDOFF.md`：本交接文档。
- `go.mod` 和 `go.sum` 记录 Go 模块及 WebSocket 依赖。模块暂用 `moemoe`，声明最低 Go 版本为 `1.23.0`。
- `server.go` 提供 WebSocket 接入与关闭，`server_test.go` 使用本地连接验证握手、重连和回收。
- `call.go` 提供协议调用，`call_test.go` 使用本地连接验证回执、超时、取消和断线。
- `connection.go` 维护连接状态、唯一读取循环、回执分发和任务结束。
- `event.go` 解析 `ready` 和群 @ 事件，并管理事件回调。`event_test.go` 验证身份、载荷、回调调用接口和生命周期。
- `message.go` 提供群事件的文本、URL 图片和独立 Markdown 回复。`message_test.go` 验证文本正文、凭据、回执、错误和连接归属，`image_test.go` 验证图片转存、发送、失败停止、取消和重连，`markdown_test.go` 验证 Markdown 请求、图片校验开关、回执和连接归属。
- `command.go` 提供命令与静态别名的一次注册、动态别名和可配置的前缀、昵称匹配，默认前缀为 `/`；`command_internal_test.go` 核对匹配与注册规则，`command_test.go` 验证本地文本命令、别名昵称回复和生命周期。
- `session.go` 提供群 @ 消息的会话捕获、等待、关闭和文本提问；`session_internal_test.go` 验证排队、超时、取消、容量和并发等待，`session_test.go` 用本地连接验证隔离、消费顺序、提问时序与连接清理。
- `examples/seasun/identity.go` 和同目录 `README.md` 提供真实 UID 命令的调用方示例及接入说明；`seasun_test.go` 使用 `testdata/seasun_identity.json` 中的 33 组 Python 执行结果，经本地连接对照回复和失败行为。
- `LICENSE.moemoe` 保留所参考、移植的 `moemoe 0.0.8` 代码的 MIT 许可证原文。

## 2. 已确认的方向

- moemoe 是独立的 Go QQ 机器人应用端框架，承担现有 Python `moemoe` 中需要迁移的通用能力，供 seasun 等业务项目引用。
- WebSocket 库使用 `github.com/coder/websocket v1.8.15`。
- 继续使用现有 `robot` 协议端，由 moemoe 兼容其 WebSocket JSON 协议；不是重新实现 QQ 登录或网关协议。
- 框架与业务分开。装备、交易行、测灵根、群授权、MongoDB 数据规则、推送文案和兼容模式属于 seasun，不直接搬进框架。
- 截图服务独立，Chromium、Jinja2、COS 不是 moemoe 核心库的必需依赖。
- 以 Go 的方式实现实际需要的能力，不逐行翻译 Python，也不把 Python `moemoe` 全部功能默认视为第一版需求。
- 直接做事、先查事实、保持极简；不借迁移扩大需求，不把建议或未验证能力写成既成事实。

原始铁律附件来自另一个搜索接口服务。已经移除了其中 Gin、`kernel/`、HTTP action 分发、令牌计数、属性计算、游戏表格和专属 MongoDB 字段等约定。后续不要把那些项目结构重新套入 moemoe。

## 3. 已检查的本地参考代码

以下路径是本机查阅位置，不是 moemoe 的运行依赖。后续读取时重新确认文件仍存在、版本未变化。

### Python moemoe

已核对安装版本为 **0.0.8**，seasun 的 `requirements.txt` 也固定为该版本。

源码目录：`C:/ProgramData/miniconda3/envs/seasun/Lib/site-packages/moemoe`。

| 文件 | 参考内容 |
|---|---|
| `app.py` | WebSocket 接入、机器人表、帧分发、命令执行、生命周期和错误钩子 |
| `bot.py` | `call`、`echo` 等待、回执处理、消息发送、上传、断线取消 |
| `event.py` | 事件结构、身份与上下文、事件回复 |
| `message.py` | Text、At、Image、Voice、File、Markdown、Keyboard、组合消息及发送体构造 |
| `command.py` | 命令注册、别名、匹配和 Args |
| `permission.py` | 框架权限 |
| `session.py` | 会话范围、事件消费、等待与关闭 |
| `errors.py`、`__init__.py` | 调用与会话错误、包导出 |
| `scheduler.py`、`loader.py`、`log.py` | 调度、Python 插件加载和日志；仅作为行为参考，是否迁移尚未决定 |

已通读该安装包的 Python 源文件，并针对迁移顺序核对了 seasun 的相关调用点。

第 5 步重新核对了 `Event.text`、`Registry.add/parse`、命令分发及 seasun 的参数处理。已用安装包执行本项目的 24 组匹配样例，对照命令是否匹配及 `Args.raw`。来源为该安装包的 `event.py:54`、`command.py:170`、`command.py:236`、`app.py:430`；上游仓库地址由包元数据提供，为 `https://github.com/nicemoe/moemoe`。原许可证保存在 `LICENSE.moemoe`。

第 6 步重新核对了 `bot.py:117` 的 URL 转存、`message.py:180` 的图片请求体构造和 `bot.py:188` 的发送流程；使用安装版 `moemoe` 和本地模拟调用对照了两个请求及转存失败时的停止行为。seasun 的 `plugin/chromed.py` 返回 `Image(self.storage.address(key))`，框架接收的仍是公网 URL，截图与存储由调用方负责。

第 7 步重新核对了 `message.py:100` 的 `Markdown`、`message.py:224` 的请求体和 `bot.py:188` 的发送流程。`verify_image=True` 对应协议字段 `force_verify_image_resource: true`，false 时省略该字段；seasun 的 `plugin/extends/content.py:296` 和 `plugin/content/config.py:488` 有实际使用。`plugin/outgoing.py` 的 Markdown 兼容转换仍属于使用方业务规则。

第 8.1 步重新核对了 `command.py` 的 `Registry.alias/parse`、`app.py` 的前缀和昵称默认值，以及 seasun 的 `plugin/common.py:377` 动态表情包别名、`plugin/context/__init__.py:207` 掷点别名和 `plugin/models/__init__.py` 的前缀、昵称读取。使用安装包实际执行了 18 组昵称和前缀样例、两种前缀优先顺序，以及动态别名的重复、冲突和无效输入规则，结果与本项目测试预期一致。

第 9 步重新核对了 `session.py:24` 的连接与身份键、`:78` 的每次等待超时、`:97` 的关闭、`:149` 的注册和归属、`:198` 的消费顺序，以及 `event.py:69` 的发送者标识优先级、`:200` 的 `capture`、`:223` 的 `prompt` 和 `app.py:401` 的会话先于命令分发。实际调用参考包括 seasun 的 `plugin/activate/config.py:206` 激活确认、`plugin/content/config.py:365` 选择序号和 `plugin/content/content.py:2019` 多次等待宏内容。使用安装版 `moemoe` 执行了会话规则对照和模拟提问验证，未调用业务数据库或真实消息接口。

第 10 步核对了 seasun 的 `UID` 真实入口、文本生成、命令包装、纯文本转换和统一错误提示，并在隔离环境执行这些原始定义与 `moemoe 0.0.8`，生成 33 组固定对照样本。另实际执行了 `Registry.add` 的静态别名冲突、重复与空白别名规则。样本保留五个业务源文件的哈希，来源及验证范围见 `examples/seasun/README.md`。

### robot 协议端

源码目录为 `D:/萌萌/robot`。第 1 步已核对请求头、主动拨号和重连，以及状态帧示例。[协议连接章节](D:/萌萌/robot/PROTOCOL.md:21) · [拨号实现](D:/萌萌/robot/wire/client.go:83)

第 3 步核对了 `main.go` 构造的 `ready.data`、`wire.NewEvent` 的消息字段处理，以及协议端测试中的事件结构。`robot` 补发积压事件后才运行连接就绪钩子，因此事件可能先于 `ready` 到达。[ready 构造](D:/萌萌/robot/main.go:121) · [事件编码](D:/萌萌/robot/wire/frame.go:30) · [事件样本](D:/萌萌/robot/wire/frame_test.go:11)

第 4 步核对了群文本请求体、`passive: "auto"` 和回执中的凭据使用信息。回复序号由 `robot` 的凭据表分配。[发送协议](D:/萌萌/robot/PROTOCOL.md:139) · [凭据处理](D:/萌萌/robot/relay.go:246) · [显式凭据测试](D:/萌萌/robot/relay_test.go:239)

第 6 步核对了 `/files` 经 `Relay.Dispatch` 透传到 QQ，`target` 不把 `/files` 当作消息发送接口。图片转存不携带 `passive`，实际消息发送继续使用 `passive: "auto"`。[请求转发](D:/萌萌/robot/relay.go:212) · [路径测试](D:/萌萌/robot/relay_test.go:60)

### seasun 调用方

业务项目：`D:/萌萌/seasun`。

| 文件 | 已识别的接入点 |
|---|---|
| `main.py` | `load_plugins`、日志初始化、ASGI 与 Uvicorn 启动 |
| `requirements.txt` | `moemoe==0.0.8` |
| `plugin/common.py` | `Driver(Moemoe, package.Logger)`，启动与关闭钩子，`on_command` 包装及统一错误处理 |
| `plugin/outgoing.py` | `PlainMessage` 及 `convert`，包含使用方的消息顺序、Markdown 兼容转换和昵称替换 |
| `plugin/chromed.py` | 现有 Jinja 与截图入口，后续迁移模板时查阅 |
| `image/template/html/`、`image/template/md/` | 图片模板与推送 Markdown 模板 |

`common.on_command` 还处理命令资料、业务检查、用法提示与业务回复，不等同于 Moemoe 自身的命令注册。迁移前区分框架能力与使用方包装。

如需运行现有 Python 参考代码，使用 Conda `seasun` 环境，不在项目里创建 venv。参考执行仅使用隔离数据和本地模拟调用，没有启动真实机器人。

## 4. 从现有实现核对的协议行为

下列旧框架行为来自本机 `moemoe 0.0.8`。连接部分已与 `robot` 协议文档和拨号源码核对。

- **连接方向**：Moemoe 提供 WebSocket 服务端，接收 robot 连接；旧框架默认路径为 `/robot`，可配置。
- **鉴权与身份**。读取 `Authorization`，移除 `Bearer ` 前缀并去掉首尾空白。配置了非空 `access_token` 才比较令牌。`X-Bot-Id` 是必需的机器人账号，与 `app_id` 不同。旧框架在 WebSocket 升级前拒绝时，Uvicorn 返回 HTTP 403。
- **事件帧**：`type: event`，通过 `app_id` 更新机器人应用身份，使用 `payload` 构造 Event。
- **状态帧**：`type: robot`，处理 `event` 和 `data`；旧实现涉及 `ready`、`gateway` 等状态。
- **调用帧**：应用端发送 `type: call`，包含字符串 `echo`、`method`、`path`；有请求体才带 `body`，需要借用被动回复凭据时带 `passive: auto`。
- **结果帧**：`type: result`，按 `echo` 唤醒对应调用，读取 `status`、`body`、`trace`；旧实现将非 2xx 状态作为调用错误。
- **调用超时**。旧框架默认 30 秒。Go 版由调用方传入 `context.Context`，发送成功后的超时只清理该调用的等待状态。
- **重复连接**：同一 `X-Bot-Id` 的新连接替换旧连接，旧连接的等待调用与任务被终止；旧连接清理时检查自己是否仍是当前实例，避免删掉新连接。
- **断线处理**：旧 `Bot.abort` 结束等待回执并取消属于该机器人的任务。
- **事件消费**：消息事件先交给会话；会话消费后不再进入命令和普通事件处理。未被消费的事件再分发到命令和事件回调。

群 @ 事件、文本回复、命令匹配、URL 图片、独立 Markdown、会话和 UID 接入的已核对行为、当前接口见第 10 至 17 节。其他事件及消息能力随对应步骤核对。

`robot` 的 `qq.Client.Do` 保留任意合法 JSON 响应体，204 空响应由 `wire.Result` 省略 `body`。旧 `Bot.call` 会把非对象的成功响应体折成 `{}`。Go 的 `Result.Body` 保留实际收到的 JSON，调用方可区分缺失字段、`null` 和其他值。[QQ 响应处理](D:/萌萌/robot/qq/client.go:163) · [robot 调用与回执](D:/萌萌/robot/PROTOCOL.md:72)

## 5. WebSocket 选型与实现约束

选择 Coder 的依据是其 context 支持、并发写入能力、`wsjson` 和较小的 API。该选择已获用户确认；没有进行本项目的吞吐、内存或稳定性压测，不承诺它一定比其他库快。

后续实现需要保留这些边界：

- 每条连接只有一个读取循环，持续处理事件、回执和控制帧；业务回调不能堵住回执读取。
- 库支持并发写入，不等于机器人注册表、等待表等应用状态自动并发安全。
- **单次请求等待超时与连接生命周期分开**。Coder 的读写 context 结束会影响连接，不能用某条命令的短超时控制共享连接的读取循环。
- 断开、超时、取消和新连接替换后，要结束对应等待与任务；不要把“支持 context”写成已经完成这些应用层行为。

已查阅的官方资料：

- [Coder WebSocket 项目](https://github.com/coder/websocket)
- [Conn 并发与错误语义](https://pkg.go.dev/github.com/coder/websocket#Conn)
- [Go 模块开发说明](https://go.dev/doc/modules/developing)

实施前以最终选定版本的文档和源码为准。

## 6. 截图分离与模板问题

这次讨论源于希望把浏览器移出机器人进程，再评估用 Go 重写业务。已有独立 Python 截图项目位于 `D:/萌萌/screenshot`，可查阅：

- `D:/萌萌/screenshot/README.md`
- `D:/萌萌/screenshot/SCREENSHOT_API.md`
- `D:/萌萌/screenshot/app.py`
- `D:/萌萌/screenshot/params.py`

本轮读到的接口是 `POST /screenshot`，接收**已经渲染的 HTML**；可传 `selector`，不传时截整页，脚本通过已有参数处理。它不是接收 Jinja 模板和业务数据的模板渲染服务。

因此 Go 业务如何生成 HTML 仍未定：曾讨论 Gonja、gojinja 的兼容性，以及保留 Python 模板渲染服务的可能性，但本交接没有可引用的兼容性验证结果，也没有确定最终方案。不要声称所有 Jinja 模板已能在 Go 中原样运行。

截图项目是独立项目，本轮没有修改或重新测试它，没有核对部署状态，也没有把机器人全部调用切换到该服务。上述资料只是迁移背景，不能自动扩展成 moemoe 的实现任务。

## 7. 未决事项与分步迁移顺序

尚未决定：

- Go 模块的正式导入路径和仓库地址。
- 当前已实现范围之外需要支持哪些事件、消息类型、命令能力、权限与会话功能。
- 后续步骤的导出 API、配置传入方式、默认值和日志接入形式。
- Python 模板的后续渲染方案。

### 迁移顺序

按下列顺序逐步实现、逐步验收。开始每一步前，只核对这一步需要的 `robot` 协议端源码或脱敏真实样本。第一轮做到第 5 步的纯文本命令闭环，后续按实际接入需求逐项推进。

1. **接入和连接生命周期**。用 `net/http` 和 `coder/websocket` 接受 `robot` 连接，按核实的 `Authorization`、`X-Bot-Id` 规则处理握手。用本地连接验证鉴权拒绝、同 ID 替换、旧连接退出时新连接仍可用，以及调用方关闭时的资源回收。
2. **协议调用和回执**。实现 `call`、`result` 与连接内的 `echo` 对应关系，保留 `status`、`body`、`trace` 和错误原因。验收乱序回执、不同连接使用同一个 `echo`、非 2xx、取消、超时与断线，以及单次等待超时后连接仍可调用。成功回执的非对象 `body` 先核对真实样本。
3. **状态与事件接收**。先按样本接收 `ready` 和一种消息事件，建议用 `GROUP_AT_MESSAGE_CREATE`。核对 `app_id`、机器人与发送者身份、消息正文和 ID。用回调发起第 2 步的调用，验证回执仍由同一连接的读取循环收到。单聊、普通群消息和通知按后续用例逐项接入。
4. **文本发送与被动回复**。沿用第 2 步的调用入口，用本地样本核对群消息发送路径、`msg_type: 0`、`msg_id` 和 `passive: auto`。用一条事件验证回复正文、回执和发送失败时的错误。通知的 `event_id`、无显式凭据的主动发送随实际用例单独验证。
5. **一个命令跑通文本闭环**。先做固定前缀、命令名和该命令用到的参数。用一个本地测试命令验证“接收消息 → 匹配命令 → 回复文本 → 收到回执”，同时覆盖未匹配、缺参和参数格式错误。
6. **图片**。单独迁移 URL 媒体转存与 `file_info` 发送，验证转存成功后的请求体，以及转存失败时错误能返回调用方、后续发送未发生。
7. **Markdown**。先验收独立的 `msg_type: 2` 请求体和回执。艾特、图文组合、引用、按钮、语音、文件及 Markdown 图片素材上传按用法各拆一步。`Message.build` 聚合文本，seasun 兼容模式的 `PlainMessage` 在有多个媒体段时按媒体分组。图文组合另用多图样例确认出包顺序。
8. **命令扩展**。按实际用法分别补别名和昵称、带引号与自由文本的参数、`to_me` 与权限、正则及 `invoke`，各自验收。重点核对 `Registry.parse` 先查命令名再做正则搜索、`Args.rest()` 的原文语义，以及 `plugin/renewal/__init__.py` 用到的正则前瞻。实际命令接入前验证权限与拒绝行为。
9. **交互会话**。先迁移等待与关闭，再接先开会话后发提问的 `prompt`。验收不同连接、不同场景和同群不同用户之间的隔离，核对 `user` 先于 `scene`、首个匹配的会话消费后跳过命令和普通事件处理、未匹配时继续分发，以及每次等待的超时、取消与断线清理。
10. **seasun 小范围接入**。先选一个依赖少的真实命令，用同一批测试事件对照回复、权限和错误表现。启动与关闭钩子、HTTP 路由和调度随具体用例独立接入，群授权、兼容转换和模板仍由业务方负责。

通常前一步验收通过后再进入下一步。本次依用户明确指令先完成第 9 步和第 10 步，保留 8.2 至 8.4 待办。第十步选择的 `UID` 不读取参数、没有群授权检查，已对照其 GROUP/to_me 注册、群 @ 回复与私聊不触发行为；这不表示通用参数与权限功能已完成。协议与并发测试使用本地连接和脱敏样本，执行 `AGENTS.md` 对应的 Go 检查。

未明确的业务与协议语义先查源码、文档和样本；仍不能确定时再问用户。普通实现细节按铁律直接处理，不把每个命名和文件拆分都变成确认事项。

## 8. 第 1 步接入与验证

在调用方的 `http.ServeMux` 上按 `robot` 的 `backend.url` 挂载处理器，旧默认路径为 `/robot`。

```go
backend := moemoe.NewServer(accessToken)
mux.Handle("/robot", backend)
```

`NewServer` 的令牌由调用方传入，空字符串表示跳过令牌比较。`Close` 停止接入、关闭 WebSocket 并等待相应处理器退出。HTTP 服务的关闭仍由调用方管理。单条消息读取上限沿用 Uvicorn 的默认值 16 MiB。

本地验证使用 Go `1.27.3`（Windows/amd64）。

- `gofmt`、`go mod verify`、`go test ./...` 和 `go vet ./...` 通过。连接生命周期测试重复运行 100 次通过。
- 本机 `robot/wire.Client` 使用测试令牌连接回环地址，完成握手、发送 `ready` 帧和退出。
- `go test -race ./...` 已尝试。当前 C 编译器 MSVC `cl.exe` 对 `-Werror` 报 `D8021`，构建未通过。

## 9. 第 2 步调用与验证

`Server.Call` 向 `botID` 当前的 WebSocket 连接发送一次调用。每条连接独立分配字符串 `echo` 并匹配回执。

```go
result, err := backend.Call(ctx, botID, moemoe.Call{
    Method: http.MethodGet,
    Path:   "/robot/status",
})
```

`Call.Body` 接收 JSON 原文，长度为零时省略 `body`。`Result.Body` 为 `nil` 表示回执省略了该字段。值为 JSON `null`、数字、字符串或数组时保留原文。非 2xx 回执同时返回 `Result` 和可通过 `errors.As` 取得的 `*CallError`，其中保留 `status`、`body`、`trace` 和 `passive`。

第 4 步增加 `Call.Passive` 和 `Result.Passive`。前者为空字符串时省略请求字段，设为 `auto` 时交给 `robot` 处理被动凭据。后者保留回执字段的 JSON 原文，缺失时为 `nil`。

调用方的 `ctx` 控制发送与等待。发送成功后，超时和取消只释放对应 `echo`，迟到的回执不影响后续调用。实际写入期间取消时，Coder 可能结束连接。断线、同 ID 替换和服务关闭都会结束本连接的等待，可用 `errors.Is(err, moemoe.ErrDisconnected)` 判断。协议帧解码失败或回执缺少必需字段时，连接退出并保留失败原因。

- `go test ./...`、`go vet ./...` 和 `go mod verify` 通过。全套测试打乱顺序执行 10 次通过，覆盖乱序回执、跨连接相同 `echo`、状态和原始 JSON、超时与取消、迟到回执、断线及连接替换。
- 使用本机 `robot/wire.Client` 和本地测试回执验证了 `call` 到 `result` 的互通。
- 本阶段也尝试了 `go test -race ./...`。Windows 上的 MSVC `cl.exe` 仍因 Go 传入的 `-Werror` 报 `D8021`，数据竞争检查未运行。

## 10. 第 3 步状态、事件与验证

`Server.OnGroupAtMessage` 注册 `GROUP_AT_MESSAGE_CREATE` 回调。回调可通过收到的事件调用原连接上的接口。

```go
err := backend.OnGroupAtMessage(func(ctx context.Context, event *moemoe.GroupAtMessage) error {
    result, err := event.Call(ctx, moemoe.Call{
        Method: http.MethodGet,
        Path:   "/robot/status",
    })
    if err != nil {
        return err
    }
    slog.Info("已查询机器人状态",
        "bot_id", event.Bot.ID,
        "message_id", event.Data.ID,
        "status", result.Status)
    return nil
})
if err != nil {
    return err
}
```

事件通过以下字段提供身份和内容。

| 字段 | 来源与含义 |
|---|---|
| `Bot.ID` | 连接头 `X-Bot-Id`，机器人账号 |
| `Bot.AppID` | 当前事件帧的 `app_id` |
| `Bot.OpenID`、`Bot.Name` | 本连接最近一次 `ready.data` 的 `openid`、`name` |
| `Bot.Ready` | 最近一次 `ready.data` 原文，尚未收到时为 `nil` |
| `ID`、`Seq` | `payload.id`、`payload.s`，`Seq` 为可选值 |
| `Data.ID`、`Data.GroupOpenID` | `payload.d.id`、`payload.d.group_openid` |
| `Data.Content` | 原始正文，保留提及和空白 |
| `Data.Author` | 分别提供 `id`、`member_openid`、`nickname`、`member_nickname` |
| `UserOpenID()` | 发言人标识，`author.id` 优先，为空才取 `member_openid`；第 10 步提取为会话与业务共用接口 |
| `Payload` | 完整 `payload` JSON，保留未知字段及缺失、`null`、零、空字符串的区别 |

`robot` 将 QQ 的 `author.username` 转成 `nickname` 后发送。框架按接收字段解析。可选字符串字段缺失或为 `null` 时，便捷字段值为空字符串，精确的字段存在性和原始值从 `Payload`、`Bot.Ready` 读取。事件与身份提供给每个回调的都是独立快照。

读取循环按到达顺序更新状态并分发事件，回调各自在 goroutine 中运行，完成顺序由实际执行决定。断线、同 ID 替换和服务关闭会取消本连接回调的 `ctx`，`event.Call` 始终绑定接收事件的原连接。回调应向下传递该 `ctx` 并配合取消退出。第 9 步起，每个回调使用连接 context 的子 context，回调返回时结束自身 context，以清理该回调创建的会话。调用方在回调外执行 `Close`，等待连接处理器和回调完成清理。回调返回的错误使用标准库 `slog` 记录一次，panic 在回调边界记录原因和堆栈。

当前事件解析覆盖 `GROUP_AT_MESSAGE_CREATE`，状态解析覆盖 `ready`。群 @ 事件要求有效的 `app_id`、`t`、消息 `id`、`group_openid` 和发送者 `id` 或 `member_openid`。格式错误会结束连接及等待调用，并保留原因。

- `gofmt`、`go test -timeout=30s -v ./...` 和 `go vet ./...` 通过。回归覆盖事件早于 `ready`、身份快照、原文保留、回调内等待回执、同时继续接收事件、断线取消、重连隔离、关闭等待、无效事件及回调错误。
- 使用本机 `robot/wire.Client`、`wire.Ready`、`wire.NewEvent` 和本地模拟回执，验证了“状态 → 事件 → 回调调用 → 回执”。
- `go test -race -timeout=30s ./...` 已尝试，当前 MSVC `cl.exe` 因 `-Werror` 报 `D8021`，数据竞争检测仍待兼容的 C 工具链。

## 11. 第 4 步文本回复与验证

`GroupAtMessage.SendText(ctx, text)` 向本事件所在群发送一条文本消息，并返回 `Result` 和调用错误。下面的回调回复收到的原始正文。

```go
err := backend.OnGroupAtMessage(func(ctx context.Context, event *moemoe.GroupAtMessage) error {
    _, err := event.SendText(ctx, event.Data.Content)
    return err
})
if err != nil {
    return err
}
```

调用经接收事件的原连接发送 `POST /v2/groups/{group_openid}/messages`。请求体包含传入的 `content`、`msg_type: 0` 和取自 `Data.ID` 的 `msg_id`，信封带 `passive: "auto"`。正文中的空白、换行、提及及空字符串按传入内容发送，`msg_seq` 由 `robot` 分配。

按照现有 `robot` 规则，指定凭据不可用时会选择该会话其他可用凭据，全部不可用时转为主动发送。`Result.Passive` 保留实际回执，例如 `{"used":true,"seq":1,"msg_id":"..."}` 或 `{"used":false}`。发送失败时，`CallError` 同样保留状态、错误体、链路号和凭据使用信息。

`SendText` 复用 `event.Call` 的回执等待、取消、超时和连接归属。旧事件在连接替换后发送会返回原连接的错误。通知回复、单聊和独立主动发送入口随对应用例推进。

- `gofmt`、`go test -timeout=30s -v ./...` 和 `go vet ./...` 通过。新增回归覆盖文本请求字段、正文原样发送、空正文、凭据使用回执、平台错误、协议端错误、一次发送的调用数量及重连后的连接归属。
- 使用本机 `robot/wire.Client`、事件编码和本地模拟回执，验证了“群事件 → 文本发送 → result 回执”的互通。
- `go test -race -timeout=30s ./...` 已尝试，MSVC `cl.exe` 仍因 `-Werror` 报 `D8021`，数据竞争检测尚未运行。

## 12. 第 5 步固定前缀命令与验证

`Server.OnCommand(name, handler)` 注册群 @ 消息命令，默认前缀为 `/`；第 8.1 步增加的前缀和昵称配置见第 15 节。命令名大小写敏感，按完整名称匹配；空名、含空白的名称、空回调和重复注册返回错误。未匹配时不执行命令，普通 `OnGroupAtMessage` 回调仍独立收到事件。

匹配正文沿用 `moemoe 0.0.8` 的规则：已知机器人 `OpenID` 时移除正文中该机器人的 `<@id>`、`<@!id>`；未知时只移除开头的一处 `<@!?[0-9A-Za-z]+>`，不会扩大到含连字符或下划线的标识。随后去掉首尾空白，读取 `/` 后的完整命令名。事件中的 `Data.Content` 和 `Payload` 保持原样。

处理函数接收 `(ctx, event, raw)`。`raw` 是上述匹配用正文中命令名之后、去除首尾空白的参数文本，保留内部空白和引号。当前不提供通用 `Args` 拆分器；处理函数按命令用途读取需要的参数并返回明确错误。下面是本地验收命令的接入形式，使用标准库 `context`、`errors`、`fmt`、`strconv`、`strings`。

```go
err := backend.OnCommand("number", func(ctx context.Context, event *moemoe.GroupAtMessage, raw string) error {
    args := strings.Fields(raw)
    if len(args) == 0 {
        return errors.New("缺少整数参数")
    }
    number, err := strconv.Atoi(args[0])
    if err != nil {
        return fmt.Errorf("整数参数格式错误: %w", err)
    }
    _, err = event.SendText(ctx, strconv.Itoa(number))
    return err
})
if err != nil {
    return err
}
```

该命令读取第一个十进制整数参数，`/number 42 extra` 回复 `42`，多余参数不拒绝；缺参或格式错误返回错误。`number` 仅用于测试和示例，不由框架自动注册。处理函数直接调用 `SendText` 取得回执；框架不会根据错误自动发送群提示，提示文案由调用方处理。

命令分发复用事件回调的任务、连接 context 和错误边界，执行时不持有命令表的锁。命令与普通回调各自持有事件快照，并发执行，不承诺完成顺序。错误保留命令名和原始原因，记录一次；断线、同 ID 替换及关闭取消命令 context，`Close` 等待回调清理，调用方应在回调外关闭服务。

第 5 步完成固定前缀和单个命令所需的参数读取。第 8.1 步已扩展别名和昵称触发，见第 15 节；第 9 步的会话见第 16 节。通用引号解析、权限、正则和 `invoke` 仍按第 7 节的后续步骤推进。

- `gofmt`、`go test -timeout=30s -v ./...` 和 `go vet ./...` 通过。覆盖精确匹配与未匹配、提及处理、原文保留、注册冲突、缺参、格式错误、多余参数、本地事件到文本回执、普通回调继续分发及关闭等待。
- 在 Conda `seasun` 环境执行安装版 `moemoe 0.0.8`，24 组匹配样例的命中结果和参数原文一致；许可证与安装包原文核对一致。
- `go test -race -timeout=30s ./...` 已尝试，MSVC `cl.exe` 因 `-Werror` 报 `D8021`，竞态检测未运行。验证仅使用本地连接和测试消息，没有发送真实群消息。

## 13. 第 6 步 URL 图片与验证

`GroupAtMessage.SendImage(ctx, url)` 将公网图片 URL 交给 QQ 转存，再向本事件所在群发送单张图片。调用方提供 `imageURL`，框架保持 URL 内容并经 `robot` 传递，图片下载和转存由 QQ 执行。

```go
err := backend.OnGroupAtMessage(func(ctx context.Context, event *moemoe.GroupAtMessage) error {
    _, err := event.SendImage(ctx, imageURL)
    return err
})
if err != nil {
    return err
}
```

发送顺序与 `moemoe 0.0.8` 一致：

1. `POST /v2/groups/{group_openid}/files`，请求体为 `file_type: 1`、调用方的 `url`、`srv_send_msg: false`，不携带 `passive`。
2. 转存成功后读取字符串 `file_info`，再调用 `POST /v2/groups/{group_openid}/messages`，请求体为 `msg_type: 7`、`media.file_info` 和本事件的 `msg_id`。信封携带 `passive: "auto"`，回复序号由 `robot` 分配。

`file_info` 是平台返回的文件信息，直接传给消息接口。本步依据[官方群聊富媒体上传文档](https://bot.q.qq.com/wiki/develop/api-v2/autogen/api/v2_groups_group_openid_files.post.html)和[官方群消息文档](https://bot.q.qq.com/wiki/develop/api-v2/autogen/api/v2_groups_group_openid_messages.post.html)核对字段与类型。

转存调用失败时返回该调用的 `Result` 和错误，不进入发送阶段。转存成功响应中的 `file_info` 缺失、为 `null`、空字符串或类型错误时，返回带操作、状态与链路号的错误，并保留转存原始 `Result`；格式错误不伪装成 HTTP 失败。发送阶段返回消息接口的 `Result` 和错误，保留原始错误码、错误体及 `passive` 回执。不会自动重试或改发文本。

两次调用都使用事件原连接及传入的 `ctx`，该 context 覆盖转存和发送整个操作。等待回执时取消只结束本次操作，迟到回执不恢复发送；同 ID 重连不会将旧图片操作转移到新连接。独立 Markdown 见第 14 节；组合消息及其他媒体仍按迁移计划逐项推进。

- `gofmt`、`go test -timeout=30s -v ./...` 和 `go vet ./...` 通过。新增本地连接测试覆盖两个请求体、不同 `echo`、发送回执与错误、转存失败后无后续发送、无效 `file_info`、两阶段取消、迟到回执以及重连清理。
- 在 Conda `seasun` 环境执行 `moemoe 0.0.8` 的实际 `Bot.upload`、`Message.build` 和 `Bot.deliver`，以本地模拟调用核对请求顺序与转存失败行为，结果一致。
- `go test -race -timeout=30s ./...` 已尝试，MSVC `cl.exe` 因 `-Werror` 报 `D8021`，竞态检测未运行。验证未调用真实 QQ 接口，未核验平台实际下载图片及群内展示效果。

## 14. 第 7 步独立 Markdown 与验证

`GroupAtMessage.SendMarkdown(ctx, markdown)` 发送一条独立 Markdown 消息。`Markdown.Content` 接收正文；`Markdown.ForceVerifyImageResource` 控制平台的图片转存校验，默认 false 时省略该协议字段，与 `moemoe 0.0.8` 一致。

```go
err := backend.OnGroupAtMessage(func(ctx context.Context, event *moemoe.GroupAtMessage) error {
    _, err := event.SendMarkdown(ctx, moemoe.Markdown{
        Content: "**你好**\r这是一条 Markdown 消息。",
    })
    return err
})
if err != nil {
    return err
}
```

请求使用 `POST /v2/groups/{group_openid}/messages`，请求体包含 `msg_type: 2`、`markdown` 和取自事件 `Data.ID` 的 `msg_id`；信封带 `passive: "auto"`，回复序号由 `robot` 分配。正文中的空白、换行、链接、图片语法和提及按调用方内容传递，空字符串也保留为 `markdown.content: ""`，不附加其他消息段或业务文案。

需要平台在 Markdown 图片转存失败时拒绝整条消息，可设置 `ForceVerifyImageResource: true`。该校验由 QQ 执行，框架透传开关并返回平台回执；图片素材上传仍按后续步骤单独接入。字段与语义已核对[官方群消息文档](https://bot.q.qq.com/wiki/develop/api-v2/autogen/api/v2_groups_group_openid_messages.post.html)中的 `MessageMarkdown`。

调用返回原始 `Result`；非 2xx 回执同时返回可由 `errors.As` 取得的 `*CallError`，保留状态、错误体、链路号和实际凭据使用信息。权限错误、图片校验错误及协议端错误均直接返回，框架不自动改发文本或重试。取消、超时与连接归属复用 `event.Call`，旧事件在同 ID 重连后发送返回原连接的断线错误。

本步完成独立 Markdown 正文及已核实的图片校验开关。其他消息段和组合发送继续按第 7 节逐项推进。

- `gofmt`、`go test -timeout=30s ./...` 和 `go vet ./...` 通过。覆盖请求体、正文原样发送、空正文、图片校验字段的省略与启用、成功回执、平台及协议端错误、一次调用无额外发送和重连后的连接归属。
- 在 Conda `seasun` 环境执行 `moemoe 0.0.8` 的 `Message.build` 和 `Bot.deliver`，使用本地模拟调用对照正文、图片校验开关、空正文与失败后不重试的行为，结果一致。
- `go test -race -timeout=30s ./...` 已尝试，MSVC `cl.exe` 仍因 `-Werror` 报 `D8021`，竞态检测未运行。验证未调用真实 QQ 接口，平台权限、图片转存和 Markdown 实际展示效果尚未实测。

## 15. 第 8 步命令扩展进度：8.1 别名和昵称

第 8 步按原计划继续拆小验收，已完成 8.1，后续顺序为 8.2「带引号与自由文本的参数」、8.3「`to_me` 与权限」、8.4「正则及 `invoke`」。8.2 需要保留 `Args.rest()` 的原文语义；8.4 需要核实命令名优先于正则的顺序，并处理 seasun 续费命令实际使用的正则前瞻。这些子步骤尚未实现；用户已另行指示先推进第 9 步，会话进度见第 16 节。

现有 `OnCommand(name, handler)` 签名和原始参数传递保持不变。新增 `AliasCommand(name, aliases...)` 为已注册命令追加别名，返回本次实际新增的名称；`name` 也可以是该命令已有的别名。新增 `SetCommandMatching(prefixes, nicknames)` 替换前缀和昵称列表，并复制传入切片。

```go
if err := backend.SetCommandMatching([]string{"/", ""}, []string{"小助手"}); err != nil {
    return err
}
if err := backend.OnCommand("echo", func(ctx context.Context, event *moemoe.GroupAtMessage, raw string) error {
    _, err := event.SendText(ctx, raw)
    return err
}); err != nil {
    return err
}
if _, err := backend.AliasCommand("echo", "回声"); err != nil {
    return err
}
```

以上配置可匹配 `/echo 内容`、`/回声 内容`、`小助手，回声 内容`，也允许直接输入 `回声 内容`。空字符串前缀是调用方显式启用的无前缀匹配；新建服务仍只使用 `/` 且无昵称。传入 `nil` 或空前缀列表会禁用按名称匹配。

昵称处理发生在已有的机器人提及和首尾空白处理之后，只移除正文开头第一个按配置顺序命中的昵称，再移除紧随其后的中文逗号、英文逗号、英文冒号、中文冒号和空格，随后去掉首尾空白。不会选择最长昵称或重复移除昵称。昵称并非必需，移除昵称后仍须命中一个已配置前缀；空昵称按 Python `moemoe` 的实际行为保留。前缀按配置顺序尝试，首个查到完整命令名或别名的匹配生效。事件原始正文不变，参数内部的引号、换行和空白继续原样交给处理函数。

别名沿用 `Registry.alias` 的动态追加规则：同一命令已有的名称静默跳过；空名称、含空白的名称及被其他命令占用的名称通过标准库 `slog` 记录警告并跳过，其他有效别名继续添加，返回值按输入顺序列出实际新增项。未知命令返回错误；新命令也不能覆盖已有别名。别名共用原命令和处理函数，处理错误仍保留主命令名及原始原因。第 10 步为 UID 的真实注册补充了 `OnCommandWithAliases`，按静态注册的整次失败规则处理冲突，见第 17 节；现有动态接口规则不变。

命令表和匹配配置使用现有锁保护，配置替换不修改已发布的切片；业务回调和日志输出均在锁外执行。服务关闭后，两项新增接口返回 `net.ErrClosed`。命令与普通事件回调的分发、连接取消和关闭等待保持原有行为。

- `gofmt`、`go test -timeout=30s ./...` 和 `go vet ./...` 通过。测试覆盖别名冲突和重复、通过已有别名追加、主命令错误、昵称与前缀顺序、空前缀和空昵称、配置副本与替换、关闭后拒绝修改，以及本地 WebSocket 上的昵称别名触发、文本回复和回执。
- 在 Conda `seasun` 环境执行 `moemoe 0.0.8`，对照 18 组昵称和前缀样例、两种前缀优先顺序及动态别名规则，结果一致。测试连接全部使用回环地址，未调用真实 QQ 接口，未修改 seasun。
- `go test -race -timeout=30s ./...` 已尝试，MSVC `cl.exe` 因 `-Werror` 报 `D8021`，竞态检测未运行。真实群内触发尚未实测；8.2 至 8.4 待分别迁移和验收。

## 16. 第 9 步群消息会话与验证

本步完成当前已支持的 `GROUP_AT_MESSAGE_CREATE` 上的会话等待、关闭、条件匹配及文本提问，先验证基础会话，再接入提问入口。未新增普通群消息、单聊或通知事件，`scene` 在当前接口中指事件所在群。

`event.Capture(ctx, scope, timeout, match)` 创建会话，返回 `*Session` 和错误。`scope` 必须显式传入 `"user"` 或 `"scene"`；`timeout` 为每次 `Wait` 的 `time.Duration`，常用 `time.Minute`，不自动补默认值。`match` 为 `nil` 时收取该范围内的所有消息，否则只收返回 true 的消息。调用方使用 `defer session.Close()`，并向创建、等待和发送传递当前操作的 context。

```go
err := backend.OnCommand("询问", func(ctx context.Context, event *moemoe.GroupAtMessage, raw string) error {
    session, err := event.Capture(ctx, "user", time.Minute, nil)
    if err != nil {
        return err
    }
    defer session.Close()
    if _, err := event.SendText(ctx, "请回复内容"); err != nil {
        return err
    }
    reply, err := session.Wait(ctx)
    if err != nil {
        return err
    }
    _, err = reply.SendText(ctx, reply.Data.Content)
    return err
})
if err != nil {
    return err
}
```

只提问一次可用 `event.PromptText(ctx, text, scope, timeout, match)`，例如 `reply, err := event.PromptText(ctx, "请回复内容", "user", time.Minute, nil)`。它先注册会话，再发送文本并等待发送回执，随后调用 `Wait`；返回或失败时关闭会话。用户回复先于发送回执到达时会排队保留。问题发送失败时原样返回发送错误，不进入等待、不改发其他消息；等待上限从发送成功后的 `Wait` 开始，传入的 context 仍覆盖整个操作。发送非文本问题或不提问直接等待时，使用 `Capture` 配合现有发送方法或 `Wait`。

匹配与消费沿用已核对的规则：

- 会话归属于原连接实例，群以 `group_openid` 区分。`user` 还要求同一发送者，取 `author.id`，为空才取 `member_openid`，不按昵称合并身份。同 ID 新连接也不能取得旧连接的会话。
- `user` 会话先于 `scene` 会话，同一范围按注册顺序尝试，首个匹配者独占该消息。被消费的事件不再执行命令或普通事件回调；全部未匹配则继续原有分发。
- 会话保存已经收到的消息，`Wait` 按到达顺序读取，包含开始等待之前收到的消息。消息仍携带原连接及自身被动回复凭据，调用回复方法不会换用触发提问的旧消息 ID。
- 匹配函数在读取循环中同步执行，并在锁外调用，只应快速判断事件数据，不能发起协议调用、等待或执行耗时业务。它得到独立事件快照。匹配函数 panic 沿用旧实现的连接失败边界，记录原因与堆栈并结束该连接，不当作普通未匹配继续分发。

每次 `Wait(ctx)` 单独开始计时，处理上一条回复所用的时间不计入下一次等待；零或负时长只用于读取已经排队的消息。无消息超时返回可用 `errors.Is(err, context.DeadlineExceeded)` 判断的错误，并注销会话；取消返回 context 错误并注销。主动 `Close()` 可重复调用，立即停止接收新消息并唤醒等待者；在 context 和连接仍有效时，已接收消息可继续读完，之后返回 `ErrSessionClosed`。

会话的创建 context 结束时自动关闭。回调中使用框架传入的 context，会话随回调返回或 panic 结束；原连接断开、同 ID 替换和服务关闭也会注销该连接的全部会话，等待返回可由 `errors.Is(err, moemoe.ErrDisconnected)` 判断的错误。单次等待超时或取消不会关闭 WebSocket，后续事件和调用仍可继续。

沿用 Python `moemoe` 默认容量，每个 `Server` 最多同时打开 1000 个会话，跨其所有连接计数；达到上限返回 `ErrTooManySessions`，关闭或连接结束会释放容量。本步未增加容量配置接口。会话排队沿用旧实现的不丢弃消息行为，调用方应及时读取并关闭会话；库未添加后台等待 goroutine、重试、持久化或业务取消口令。

- `gofmt`、`go test -timeout=30s ./...` 和 `go vet ./...` 通过。测试覆盖连接、群和用户隔离，发送者标识优先级，`user` 优先及首个匹配，事件消费与未匹配继续分发，提前排队与关闭后读完，每次等待计时，取消、回调退出、重连与关闭，容量释放和多个等待者不重复收取消息。
- 本地 WebSocket 验证了文本提问请求、回复先于发送回执、筛选拒绝、提问失败保留平台错误、超时与取消后的清理、连接继续可用，以及匹配 panic 记录一次并结束连接。
- 在 Conda `seasun` 环境实际执行 `moemoe 0.0.8` 的会话键、消费顺序、排队关闭、每次等待超时、任务结束清理和默认容量；通过模拟 `Bot.deliver` 对照 `Event.prompt` 的先注册后发送、提前回复和失败清理。结果与本步规则一致，未访问真实 QQ 接口、凭据或业务数据库，未修改 seasun。
- `go test -race -timeout=30s ./...` 已尝试，仍因 MSVC `cl.exe` 对 `-Werror` 报 `D8021` 而无法构建，竞态检测未运行。真实群内交互和其他事件场景尚未实测；第 8.2 至 8.4 步仍待完成。

## 17. 第 10 步 seasun UID 接入与验证

已将 seasun 的 `UID` 迁为独立调用方示例 `examples/seasun`，保留主名、四个别名、身份文本顺序和发送失败时的业务提示。核心库不依赖该示例，不含群授权、数据库、模板或业务错误码文案。原项目仍为 Python，本步未修改其文件、启动程序或部署。

```go
if err := backend.OnCommandWithAliases("UID", []string{"uid", "openid", "GID", "gid"}, seasun.Identity); err != nil {
    return err
}
```

示例导入 `moemoe/examples/seasun`，完整接入与来源说明见 `examples/seasun/README.md`。`UID` 忽略参数，原注册为 `GROUP`、`to_me=True`、无业务 checks，拒绝不回复。当前接入范围为群 @ 消息；私聊不触发，普通群消息和通用权限接口尚未迁移。

新增 `OnCommandWithAliases(name, aliases, handler)` 将主名及静态别名一次注册。任意名称冲突或本次列表重复时整次失败；静态别名保留原字符串，空字符串和包含空白的别名不能由匹配器触发，与 `Registry.add` 相同。现有 `OnCommand` 共用该注册实现、签名不变；`AliasCommand` 仍按动态追加规则警告并跳过无效项。新增 `event.UserOpenID()` 提取已存在的发送者标识规则，由会话匹配和调用方共用。

使用隔离的原始 UID 入口、`common.on_command/report`、纯文本 `convert` 与安装版 `moemoe` 执行 33 组输入，结果保存至 `testdata/seasun_identity.json`。Go 回归通过本地 WebSocket 运行同一批输入，比较命令触发、请求顺序、正文和错误提示，验证失败后原始 `CallError` 保留且日志只在框架边界记录一次。新增静态别名测试验证冲突时没有部分注册、共用原命令及错误主名。

样本覆盖主名与别名、参数忽略、昵称前缀、身份字段、ready 前后的消息、私聊和未匹配事件、四个业务错误码及字段优先级、错误码类型、协议端错误和提示发送失败。未访问真实 QQ 接口、真实凭据或业务数据库；Go 测试不依赖 Python 安装。第 8.2 至 8.4 步继续保留为后续独立任务。

## 18. 第十步后的铁律自查

按用户要求逐文件检查当前核心源码、调用方示例、测试、样本、依赖及相关文档，核对协议字段、错误传播、共享状态同步、回执与连接归属、会话消费和关闭、回调边界、业务与框架分离以及已实现范围。

发现并修复 `Session.Wait` 的断线原因丢失：连接 context 可能先于读取循环清理而取消，原实现此时仅返回 `context.Canceled`。新增回归在修复前确认失败；修复后统一在等待循环检查连接结束状态，返回 `ErrDisconnected` 并保留原始 context 原因。正常等待、手动关闭后读取排队消息、超时和单次取消规则不变。

- `gofmt -l .` 无输出；`go test -timeout=30s ./...`、`go vet ./...`、`go mod verify` 通过，包含 33 组 UID 对照和新增的会话断线原因回归。
- 静态别名规则与 `moemoe 0.0.8` 实际执行一致；`LICENSE.moemoe` 与安装包原文相同，样本记录的五个业务源文件哈希与本地来源一致。
- 再次尝试 `go test -race -timeout=30s ./...`，仍因本机 MSVC `cl.exe` 不接受 Go 的 `-Werror` 参数而构建失败，竞态检测未执行。Go 遥测提示无权创建用户目录下的 token 文件，未影响上述成功检查的退出状态。

本轮未新增运行依赖，临时参考程序与 Go 构建缓存均放系统临时目录。真实 QQ 收发、平台展示和线上服务切换未验证；不得将本地对照通过视为完整 seasun 迁移完成。
