# moemoe（Go）会话交接

更新于 2026-11-26（Asia/Shanghai）。

## 1. 从哪里继续

项目目录：`D:/萌萌/GoBot`。先阅读该目录的 `AGENTS.md`，再阅读本文件。

当前库名、Go 模块名和包名统一为 `moemoe`。文中引用的 Python `moemoe 0.0.8` 是迁移参考实现，正式 Go 仓库导入路径仍待确定。

2026-11-25 统一改名后，`gofmt -l .` 无输出，`go test -timeout=30s ./...`、`go vet ./...`、`go mod verify` 通过，`go list` 确认根包为 `moemoe`。19 个 Go 文件与改名前副本核对，仅名称和来源注释调整；未改动运行逻辑。本次未重复竞态检测，既有工具链限制见第 18 节。

用户已同意按第 7 节分步迁移。当前完成第 1 至 7 步、第 8.1 至 8.4 步命令扩展、第 9 步会话，以及第 10 步 seasun `UID` 独立调用方示例与本地对照验收。第 8.3 步统一群 @、普通群和私聊的事件接口，见第 20 节；第 8.4 步完成正则与 `Invoke`，经用户确认统一命令回调为 `CommandInput`，迁移说明和验证见第 21 节。上述 Go 迁移未修改原 Python seasun 的业务代码、未切换部署。

2026-11-25 已重新对照 Python `moemoe 0.0.8` 的全部 12 个源码文件，补充剩余能力清单和框架后续顺序，见第 22 节。框架第 11 步及以后按业务实际依赖分别插入。seasun Go 已完成 S1.1 至 S3.5，目录调整 R1 至 R7.3 全部完成。共享配置、MongoDB、HTTP、命令执行及可选参数能力归入 `src/common`。十一项业务命令按用途归入 `src/app/query`、`src/app/auth`、`src/app/group`；娱乐模块待后续业务迁移时建立。根目录生产实现仍仅 `main.go`、`commands.go`，Windows `seasun.exe` 已更新，最近验收见第 47 节。**用户要求写完停下，当前仅完成交接，不能自动继续。下一步 S3.6：删除角色、清空角色，待用户安排。** [项目目录](../new/seasun/README.md#目录规划) · [拆分顺序](SEASUN_MIGRATION.md#目录拆分顺序)

2026-11-25 按用户后续要求修正 Python seasun 的昵称读取：Conda 环境已从 `moemoe 0.0.8` 更新到本地已有的 `0.0.9`，业务继续使用 `event.username`。修正范围与验证见第 23 节，Go 后续迁移步骤未实施。

2026-11-25 用户已指定 seasun Go 目录为 **`D:/萌萌/new/seasun`**，并要求先迁入、优化 Python 版铁律。该目录已有 [Go 版 AGENTS.md](D:/萌萌/new/seasun/AGENTS.md)，见第 25 节；后续 S1.1 已建立 `seasun` 模块与 UID 程序，运行说明见 [业务 README](D:/萌萌/new/seasun/README.md)。

当前项目文件

- `AGENTS.md`：适用于 moemoe 的 10 部分项目铁律，包含“该重构就重构，不修修补补”。
- `HANDOFF.md`：本交接文档。
- `SEASUN_MIGRATION.md` 记录 seasun Go 各小步的依赖、范围和验收结果。S1、S2、S3.1 至 S3.5 及目录调整 R1 至 R7.3 已完成。
- `go.mod` 和 `go.sum` 记录 Go 模块及 WebSocket、正则依赖。模块暂用 `moemoe`，声明最低 Go 版本为 `1.23.0`。
- `server.go` 提供 WebSocket 接入与关闭，`server_test.go` 使用本地连接验证握手、重连和回收。
- `call.go` 提供协议调用，`call_test.go` 使用本地连接验证回执、超时、取消和断线。
- `connection.go` 维护连接状态、唯一读取循环、回执分发和任务结束。
- `event.go` 解析 `ready` 及三类消息事件，提供 `MessageEvent`、`Text/ToMe/IsGroup/Role/UserOpenID`，并管理消息回调。`event_test.go` 验证身份、载荷、回调调用接口和生命周期。
- `message.go` 提供群聊和私聊的文本、URL 图片和独立 Markdown 回复。`message_test.go` 验证正文、场景路由、凭据、回执、错误和连接归属，`image_test.go` 验证图片转存、发送、失败停止、取消和重连，`markdown_test.go` 验证 Markdown 请求、图片校验开关、回执和连接归属。
- `command.go` 提供命令注册、别名、前缀、昵称、正则、只读 `MatchCommand` 和直接调用 `Invoke`，默认前缀为 `/`；`command_internal_test.go` 核对匹配与注册规则，`command_test.go` 验证本地文本命令、别名昵称回复和生命周期。`pattern_test.go`、`invoke_test.go` 使用 `testdata/commands.json` 的 89 组匹配、21 组调用结果对照 Python，并验证捕获组、超时、取消与嵌套调用。
- `permission.go` 提供同步权限谓词、短路组合和超级用户配置。`permission_test.go` 使用 `testdata/permissions.json` 的 57 组事件与权限、24 组命令执行结果，经本地 WebSocket 对照 Python，并验证拒绝发送失败及 panic；`permission_internal_test.go` 验证检查顺序、配置快照和隔离。
- `args.go` 提供显式参数解析、下标读取和剩余文本；`args_test.go` 使用 `testdata/args.json` 的 Python 执行结果核对正常输入，并验证用户确认的严格语法错误规则。`command_test.go` 同时验证带引号整数和自由文本回复。
- `session.go` 提供三类消息的会话捕获、等待、关闭和文本提问；`session_internal_test.go` 验证排队、超时、取消、容量和并发等待，`session_test.go` 用本地连接验证群聊和私聊隔离、消费顺序、提问时序与连接清理。
- `examples/seasun/README.md` 保留 S1.2 迁移说明。原 UID 实现、业务回归及 33 组样本已迁入 `D:/萌萌/new/seasun`，旧示例导出函数不再提供，核心接口保持不变。
- `LICENSE.moemoe` 保留所参考、移植的 `moemoe 0.0.8` 代码的 MIT 许可证原文。
- `LICENSE.regexp2` 保留新增正则依赖 `github.com/dlclark/regexp2 v1.12.0` 的许可证原文。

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

此前迁移及第 22 节对照使用 **0.0.8**，当时 seasun 的 `requirements.txt` 也固定为该版本。第 23 节昵称修正后，Conda 安装版本与依赖声明均为 **0.0.9**；既有对照样本及许可证的 `0.0.8` 来源记录保留。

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

补做第 8.2 步时核对了 `command.py` 的 `Args` 和本机 Python 3.11.17 的 `shlex.split`。seasun 的 `plugin/common.py:181` 使用 `rest(1)` 处理服务器后面的查询文本，`plugin/manager.py:243` 使用 `rest()` 读取欢迎语，`plugin/activate/__init__.py:18` 使用 `rest(2)` 读取备注。45 组样本由实际 Python 执行生成，包含 37 组合法输入和 8 组语法错误；严格报错规则及接入方式见第 19 节。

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

通常前一步验收通过后再进入下一步。依用户明确指令先完成第 9 步和第 10 步后，现已补做第 8.2、8.3、8.4 步。第十步选择的 `UID` 不读取参数、没有群授权检查；第 8.3 步已改用真实的 Group 权限注册，并保留私聊静默拒绝的原行为。协议与并发测试使用本地连接和脱敏样本，执行 `AGENTS.md` 对应的 Go 检查。

上述为已完成的首轮范围，不代表 Python 框架全部能力已迁移。第 22 节记录本轮重新核对的缺口、无需照搬的能力，以及从第 11 步继续的顺序；不将该计划视为一次性实现所有剩余功能的授权。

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
err := backend.OnGroupAtMessage(func(ctx context.Context, event *moemoe.MessageEvent) error {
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
| `Type` | `payload.t`，区分三类消息 |
| `Data.Author` | 提供 `id`、`member_openid`、`user_openid`、`member_role`、`nickname`、`member_nickname` |
| `UserOpenID()` | 依次取 `author.id`、`member_openid`、`user_openid` 的首个非空值，会话与权限使用同一规则 |
| `Payload` | 完整 `payload` JSON，保留未知字段及缺失、`null`、零、空字符串的区别 |

`robot` 将 QQ 的 `author.username` 转成 `nickname` 后发送。框架按接收字段解析。可选字符串字段缺失或为 `null` 时，便捷字段值为空字符串，精确的字段存在性和原始值从 `Payload`、`Bot.Ready` 读取。事件与身份提供给每个回调的都是独立快照。

读取循环按到达顺序更新状态并分发事件，回调各自在 goroutine 中运行，完成顺序由实际执行决定。断线、同 ID 替换和服务关闭会取消本连接回调的 `ctx`，`event.Call` 始终绑定接收事件的原连接。回调应向下传递该 `ctx` 并配合取消退出。第 9 步起，每个回调使用连接 context 的子 context，回调返回时结束自身 context，以清理该回调创建的会话。调用方在回调外执行 `Close`，等待连接处理器和回调完成清理。回调返回的错误使用标准库 `slog` 记录一次，panic 在回调边界记录原因和堆栈。

第 8.3 步已将事件解析扩展为 `GROUP_AT_MESSAGE_CREATE`、`GROUP_MESSAGE_CREATE`、`C2C_MESSAGE_CREATE`，状态解析仍覆盖 `ready`。三类消息要求有效的 `app_id`、`t`、消息 `id` 和发送者标识，群消息还要求有效的 `group_openid`。格式错误会结束连接及等待调用，并保留原因。

- `gofmt`、`go test -timeout=30s -v ./...` 和 `go vet ./...` 通过。回归覆盖事件早于 `ready`、身份快照、原文保留、回调内等待回执、同时继续接收事件、断线取消、重连隔离、关闭等待、无效事件及回调错误。
- 使用本机 `robot/wire.Client`、`wire.Ready`、`wire.NewEvent` 和本地模拟回执，验证了“状态 → 事件 → 回调调用 → 回执”。
- `go test -race -timeout=30s ./...` 已尝试，当前 MSVC `cl.exe` 因 `-Werror` 报 `D8021`，数据竞争检测仍待兼容的 C 工具链。

## 11. 第 4 步文本回复与验证

`MessageEvent.SendText(ctx, text)` 向本事件所在群发送一条文本消息，并返回 `Result` 和调用错误。下面的回调回复收到的原始正文。

```go
err := backend.OnGroupAtMessage(func(ctx context.Context, event *moemoe.MessageEvent) error {
    _, err := event.SendText(ctx, event.Data.Content)
    return err
})
if err != nil {
    return err
}
```

调用经接收事件的原连接发送 `POST /v2/groups/{group_openid}/messages`。请求体包含传入的 `content`、`msg_type: 0` 和取自 `Data.ID` 的 `msg_id`，信封带 `passive: "auto"`。正文中的空白、换行、提及及空字符串按传入内容发送，`msg_seq` 由 `robot` 分配。

按照现有 `robot` 规则，指定凭据不可用时会选择该会话其他可用凭据，全部不可用时转为主动发送。`Result.Passive` 保留实际回执，例如 `{"used":true,"seq":1,"msg_id":"..."}` 或 `{"used":false}`。发送失败时，`CallError` 同样保留状态、错误体、链路号和凭据使用信息。

`SendText` 复用 `event.Call` 的回执等待、取消、超时和连接归属。旧事件在连接替换后发送会返回原连接的错误。第 8.3 步已支持单聊回复，使用 `/v2/users/{user_openid}/messages`；通知回复和独立主动发送入口仍待对应用例。

- `gofmt`、`go test -timeout=30s -v ./...` 和 `go vet ./...` 通过。新增回归覆盖文本请求字段、正文原样发送、空正文、凭据使用回执、平台错误、协议端错误、一次发送的调用数量及重连后的连接归属。
- 使用本机 `robot/wire.Client`、事件编码和本地模拟回执，验证了“群事件 → 文本发送 → result 回执”的互通。
- `go test -race -timeout=30s ./...` 已尝试，MSVC `cl.exe` 仍因 `-Werror` 报 `D8021`，数据竞争检测尚未运行。

## 12. 第 5 步固定前缀命令与验证

`Server.OnCommand(name, handler)` 注册三类消息共用的命令，默认前缀为 `/`；第 8.1 步增加的前缀和昵称配置见第 15 节，第 8.3 步的访问条件见第 20 节。命令名大小写敏感，按完整名称匹配；空名、含空白的名称、空回调和重复注册返回错误。未匹配时不执行命令，消息回调仍独立收到事件。

匹配正文使用 `event.Text()`：已知机器人 `OpenID` 时移除正文中该机器人的 `<@id>`、`<@!id>`；未知时仅群 @ 事件移除开头的一处 `<@!?[0-9A-Za-z]+>`，不会扩大到含连字符或下划线的标识。随后去掉首尾空白，读取 `/` 后的完整命令名。事件中的 `Data.Content` 和 `Payload` 保持原样。

处理函数接收 `(ctx, event, input)`，第三个参数在第 8.4 步统一为 `CommandInput`。按名称触发时，`input.Raw` 是上述匹配用正文中命令名之后、去除首尾空白的参数文本，保留内部空白和引号。第 8.2 步新增显式 `ParseArgs`，处理函数按命令用途读取需要的参数并返回明确错误。下面是已更新的本地验收命令，使用标准库 `context`、`errors`、`fmt`、`strconv`。

```go
err := backend.OnCommand("number", func(ctx context.Context, event *moemoe.MessageEvent, input moemoe.CommandInput) error {
    args, err := moemoe.ParseArgs(input.Raw)
    if err != nil {
        return err
    }
    first, ok := args.Get(0)
    if !ok {
        return errors.New("缺少整数参数")
    }
    number, err := strconv.Atoi(first)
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

第 5 步完成固定前缀和单个命令所需的参数读取。别名和昵称见第 15 节，会话见第 16 节，引号解析见第 19 节，to_me 与权限见第 20 节，正则和 `Invoke` 见第 21 节。

- `gofmt`、`go test -timeout=30s -v ./...` 和 `go vet ./...` 通过。覆盖精确匹配与未匹配、提及处理、原文保留、注册冲突、缺参、格式错误、多余参数、本地事件到文本回执、普通回调继续分发及关闭等待。
- 在 Conda `seasun` 环境执行安装版 `moemoe 0.0.8`，24 组匹配样例的命中结果和参数原文一致；许可证与安装包原文核对一致。
- `go test -race -timeout=30s ./...` 已尝试，MSVC `cl.exe` 因 `-Werror` 报 `D8021`，竞态检测未运行。验证仅使用本地连接和测试消息，没有发送真实群消息。

## 13. 第 6 步 URL 图片与验证

`MessageEvent.SendImage(ctx, url)` 将公网图片 URL 交给 QQ 转存，再向本事件所在群发送单张图片。调用方提供 `imageURL`，框架保持 URL 内容并经 `robot` 传递，图片下载和转存由 QQ 执行。

```go
err := backend.OnGroupAtMessage(func(ctx context.Context, event *moemoe.MessageEvent) error {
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

`MessageEvent.SendMarkdown(ctx, markdown)` 发送一条独立 Markdown 消息。`Markdown.Content` 接收正文；`Markdown.ForceVerifyImageResource` 控制平台的图片转存校验，默认 false 时省略该协议字段，与 `moemoe 0.0.8` 一致。

```go
err := backend.OnGroupAtMessage(func(ctx context.Context, event *moemoe.MessageEvent) error {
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

第 8 步按原计划拆小验收，8.1 至 8.4 均已完成。第 8.2 步的参数语义见第 19 节，第 8.3 步见第 20 节，第 8.4 步的正则及 `Invoke` 见第 21 节。第 9 步会话进度见第 16 节。

第 8.1 步保持了原始参数传递；第 8.3 步将回调事件类型统一为 `*MessageEvent`，第 8.4 步将第三个参数统一为 `CommandInput`。`AliasCommand(name, aliases...)` 为已注册命令追加别名，返回本次实际新增的名称；`name` 也可以是该命令已有的别名。`SetCommandMatching(prefixes, nicknames)` 替换前缀和昵称列表，并复制传入切片。

```go
if err := backend.SetCommandMatching([]string{"/", ""}, []string{"小助手"}); err != nil {
    return err
}
if err := backend.OnCommand("echo", func(ctx context.Context, event *moemoe.MessageEvent, input moemoe.CommandInput) error {
    _, err := event.SendText(ctx, input.Raw)
    return err
}); err != nil {
    return err
}
if _, err := backend.AliasCommand("echo", "回声"); err != nil {
    return err
}
```

以上配置可匹配 `/echo 内容`、`/回声 内容`、`小助手，回声 内容`，也允许直接输入 `回声 内容`。空字符串前缀是调用方显式启用的无前缀匹配；新建服务仍只使用 `/` 且无昵称。传入 `nil` 或空前缀列表会禁用按名称匹配。

昵称处理发生在已有的机器人提及和首尾空白处理之后，只移除正文开头第一个按配置顺序命中的昵称，再移除紧随其后的中文逗号、英文逗号、英文冒号、中文冒号和空格，随后去掉首尾空白。不会选择最长昵称或重复移除昵称。昵称并非必需，按名称匹配时仍须命中一个已配置前缀；空昵称按 Python `moemoe` 的实际行为保留。前缀按配置顺序尝试，首个查到完整命令名或别名的匹配生效。事件原始正文不变，参数内部的引号、换行和空白继续原样交给处理函数。

别名沿用 `Registry.alias` 的动态追加规则：同一命令已有的名称静默跳过；空名称、含空白的名称及被其他命令占用的名称通过标准库 `slog` 记录警告并跳过，其他有效别名继续添加，返回值按输入顺序列出实际新增项。未知命令返回错误；新命令也不能覆盖已有别名。别名共用原命令和处理函数，处理错误仍保留主命令名及原始原因。第 10 步为 UID 的真实注册补充了 `OnCommandWithAliases`，按静态注册的整次失败规则处理冲突，见第 17 节；现有动态接口规则不变。

命令表和匹配配置使用现有锁保护，配置替换不修改已发布的切片；业务回调和日志输出均在锁外执行。服务关闭后，两项新增接口返回 `net.ErrClosed`。命令与普通事件回调的分发、连接取消和关闭等待保持原有行为。

- `gofmt`、`go test -timeout=30s ./...` 和 `go vet ./...` 通过。测试覆盖别名冲突和重复、通过已有别名追加、主命令错误、昵称与前缀顺序、空前缀和空昵称、配置副本与替换、关闭后拒绝修改，以及本地 WebSocket 上的昵称别名触发、文本回复和回执。
- 在 Conda `seasun` 环境执行 `moemoe 0.0.8`，对照 18 组昵称和前缀样例、两种前缀优先顺序及动态别名规则，结果一致。测试连接全部使用回环地址，未调用真实 QQ 接口，未修改 seasun。
- `go test -race -timeout=30s ./...` 已尝试，MSVC `cl.exe` 因 `-Werror` 报 `D8021`，竞态检测未运行。真实群内触发尚未实测；8.2 至 8.4 已另行完成，见第 19 至 21 节。

## 16. 第 9 步群消息会话与验证

第 9 步先完成群 @ 消息上的会话等待、关闭、条件匹配及文本提问；第 8.3 步已扩展为三类消息。`scene` 以群 openid 或私聊对方 openid 区分，并包含群聊、私聊类型，同名标识不会合并；通知事件尚未接入。

`event.Capture(ctx, scope, timeout, match)` 创建会话，返回 `*Session` 和错误。`scope` 必须显式传入 `"user"` 或 `"scene"`；`timeout` 为每次 `Wait` 的 `time.Duration`，常用 `time.Minute`，不自动补默认值。`match` 为 `nil` 时收取该范围内的所有消息，否则只收返回 true 的消息。调用方使用 `defer session.Close()`，并向创建、等待和发送传递当前操作的 context。

```go
err := backend.OnCommand("询问", func(ctx context.Context, event *moemoe.MessageEvent, _ moemoe.CommandInput) error {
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

- 会话归属于原连接实例和消息场景，`user` 还要求相同的 `UserOpenID()`，不按昵称合并身份。群 @ 和普通群消息属于同一群聊场景；私聊的 `scene` 也不会接收其他对方的消息。同 ID 新连接不能取得旧连接的会话。
- `user` 会话先于 `scene` 会话，同一范围按注册顺序尝试，首个匹配者独占该消息。被消费的事件不再执行命令或普通事件回调；全部未匹配则继续原有分发。
- 会话保存已经收到的消息，`Wait` 按到达顺序读取，包含开始等待之前收到的消息。消息仍携带原连接及自身被动回复凭据，调用回复方法不会换用触发提问的旧消息 ID。
- 匹配函数在读取循环中同步执行，并在锁外调用，只应快速判断事件数据，不能发起协议调用、等待或执行耗时业务。它得到独立事件快照。匹配函数 panic 在会话匹配边界记录一次原因与堆栈并关闭该异常会话，不中断机器人连接，也不当作普通未匹配继续分发。

每次 `Wait(ctx)` 单独开始计时，处理上一条回复所用的时间不计入下一次等待；零或负时长只用于读取已经排队的消息。无消息超时返回可用 `errors.Is(err, context.DeadlineExceeded)` 判断的错误，并注销会话；取消返回 context 错误并注销。主动 `Close()` 可重复调用，立即停止接收新消息并唤醒等待者；在 context 和连接仍有效时，已接收消息可继续读完，之后返回 `ErrSessionClosed`。

会话的创建 context 结束时自动关闭。回调中使用框架传入的 context，会话随回调返回或 panic 结束；原连接断开、同 ID 替换和服务关闭也会注销该连接的全部会话，等待返回可由 `errors.Is(err, moemoe.ErrDisconnected)` 判断的错误。单次等待超时或取消不会关闭 WebSocket，后续事件和调用仍可继续。

沿用 Python `moemoe` 默认容量，每个 `Server` 最多同时打开 1000 个会话，跨其所有连接计数；达到上限返回 `ErrTooManySessions`，关闭或连接结束会释放容量。本步未增加容量配置接口。会话排队沿用旧实现的不丢弃消息行为，调用方应及时读取并关闭会话；库未添加后台等待 goroutine、重试、持久化或业务取消口令。

- `gofmt`、`go test -timeout=30s ./...` 和 `go vet ./...` 通过。测试覆盖连接、群和用户隔离，发送者标识优先级，`user` 优先及首个匹配，事件消费与未匹配继续分发，提前排队与关闭后读完，每次等待计时，取消、回调退出、重连与关闭，容量释放和多个等待者不重复收取消息。
- 本地 WebSocket 验证了文本提问请求、回复先于发送回执、筛选拒绝、提问失败保留平台错误、超时与取消后的清理、连接继续可用，以及匹配 panic 记录一次、关闭异常会话并保持连接可用。
- 在 Conda `seasun` 环境实际执行 `moemoe 0.0.8` 的会话键、消费顺序、排队关闭、每次等待超时、任务结束清理和默认容量；通过模拟 `Bot.deliver` 对照 `Event.prompt` 的先注册后发送、提前回复和失败清理。结果与本步规则一致，未访问真实 QQ 接口、凭据或业务数据库，未修改 seasun。
- `go test -race -timeout=30s ./...` 已尝试，仍因 MSVC `cl.exe` 对 `-Werror` 报 `D8021` 而无法构建，竞态检测未运行。真实 QQ 交互尚未实测；第 8.2 至 8.4 步已另行完成，见第 19 至 21 节。

## 17. 第 10 步 seasun UID 接入与验证

本节为第 10 步的历史记录。后续 S1.2 已经用户确认，将 UID 示例代码、测试和样本迁入独立 seasun；下面的旧示例注册代码不再适用于当前模块，最新入口见 [业务 README](D:/萌萌/new/seasun/README.md) 和第 27 节。

第 10 步当时将 seasun 的 `UID` 迁为独立调用方示例 `examples/seasun`，保留主名、四个别名、身份文本顺序和发送失败时的业务提示。核心库不依赖该示例，不含群授权、数据库、模板或业务错误码文案。原项目仍为 Python，本步未修改其文件、启动程序或部署。

```go
if err := backend.RegisterCommand(moemoe.Command{
    Name: "UID", Aliases: []string{"uid", "openid", "GID", "gid"},
    Permission: moemoe.Group, Handler: seasun.Identity,
}); err != nil {
    return err
}
```

示例导入 `moemoe/examples/seasun`，完整接入与来源说明见 `examples/seasun/README.md`。`UID` 忽略参数，原注册为 `GROUP`、`to_me=True`、无业务 checks，拒绝不回复。第 8.3 步改为上述权限注册，支持群 @ 和精确提及机器人的普通群消息；私聊、未提及机器人的普通群消息均静默拒绝。

第 10 步增加 `OnCommandWithAliases(name, aliases, handler)`，将主名及静态别名一次注册。任意名称冲突或本次列表重复时整次失败；静态别名保留原字符串，空字符串和包含空白的别名不能由匹配器触发，与 `Registry.add` 相同。第 8.3 步将注册逻辑统一到 `RegisterCommand`，现有两个便捷入口继续复用它，回调使用 `*MessageEvent`；`AliasCommand` 仍按动态追加规则警告并跳过无效项。`event.UserOpenID()` 由会话、权限和调用方共用。

使用隔离的原始 UID 入口、`common.on_command/report`、纯文本 `convert` 与安装版 `moemoe` 执行 33 组输入，结果保存至 `testdata/seasun_identity.json`。Go 回归通过本地 WebSocket 运行同一批输入，比较命令触发、请求顺序、正文和错误提示，验证失败后原始 `CallError` 保留且日志只在框架边界记录一次。新增静态别名测试验证冲突时没有部分注册、共用原命令及错误主名。

样本覆盖主名与别名、参数忽略、昵称前缀、身份字段、ready 前后的消息、私聊和未匹配事件、四个业务错误码及字段优先级、错误码类型、协议端错误和提示发送失败。未访问真实 QQ 接口、真实凭据或业务数据库；Go 测试不依赖 Python 安装。第 8.2 至 8.4 步已另行完成，见第 19 至 21 节。

## 18. 第十步后的铁律自查

按用户要求逐文件检查当前核心源码、调用方示例、测试、样本、依赖及相关文档，核对协议字段、错误传播、共享状态同步、回执与连接归属、会话消费和关闭、回调边界、业务与框架分离以及已实现范围。

发现并修复 `Session.Wait` 的断线原因丢失：连接 context 可能先于读取循环清理而取消，原实现此时仅返回 `context.Canceled`。新增回归在修复前确认失败；修复后统一在等待循环检查连接结束状态，返回 `ErrDisconnected` 并保留原始 context 原因。正常等待、手动关闭后读取排队消息、超时和单次取消规则不变。

- `gofmt -l .` 无输出；`go test -timeout=30s ./...`、`go vet ./...`、`go mod verify` 通过，包含 33 组 UID 对照和新增的会话断线原因回归。
- 静态别名规则与 `moemoe 0.0.8` 实际执行一致；`LICENSE.moemoe` 与安装包原文相同，样本记录的五个业务源文件哈希与本地来源一致。
- 再次尝试 `go test -race -timeout=30s ./...`，仍因本机 MSVC `cl.exe` 不接受 Go 的 `-Werror` 参数而构建失败，竞态检测未执行。Go 遥测提示无权创建用户目录下的 token 文件，未影响上述成功检查的退出状态。

本轮未新增运行依赖，临时参考程序与 Go 构建缓存均放系统临时目录。真实 QQ 收发、平台展示和线上服务切换未验证；不得将本地对照通过视为完整 seasun 迁移完成。

## 19. 第 8.2 步引号和自由文本参数

`ParseArgs(raw) (Args, error)` 为命令提供显式参数解析，使用 Go 标准库实现。第 8.4 步已将全部命令回调的第三个参数统一为 `CommandInput`，不自动解析或拒绝正文。需要整个正文的命令可直接使用 `input.Raw`；需要按参数拆分的命令自行调用 `ParseArgs(input.Raw)` 并处理错误。

用户在 2026-11-25 明确确认：少写引号等格式错误应返回明确错误，要求补齐引号。Python `Args` 原本会在 `shlex.split` 报错后退回 `str.split()`；Go 本步不采用该回退。未闭合单引号或双引号返回 `ErrUnclosedQuote`，缺少待转义字符返回 `ErrIncompleteEscape`，可由 `errors.Is` 判断，失败不返回部分解析结果。框架不会自动发送群提示。

合法输入保留已核实的规则：

- 首尾空白按已有 Python 空白规则移除，包含 Unicode 空白和 U+001C 至 U+001F；拆分时仅空格、制表符、回车、换行充当分隔符，内部其他空白保持为普通字符。
- ASCII 单引号与双引号可包住含空白的参数；相邻的带引号和普通文本合为同一个参数。空引号产生一个存在但内容为空的参数，中文弯引号按普通字符处理。
- 单引号内字符原样保留；引号外反斜杠转义下一个字符；双引号内只移除 `\"` 和 `\\` 的转义反斜杠，其他反斜杠保留。不会展开变量、执行命令或把 `#` 解释为注释。

`Args.Raw` 是去掉首尾空白的原文，内部引号、转义、换行和空白不变；`Args.Parts` 是解析后的切片，可用 Go 的 `len`、下标和 `range`。`Get(index)` 返回 `(string, bool)`，负下标和越界为 false，空引号参数则返回 `("", true)`；必填校验和默认值由命令决定。整数转换继续使用 `strconv.Atoi` 并处理错误，本步不增加吞掉转换错误的默认值接口。

`Rest(start)` 的两种行为分别对应 Python 原实现：

| 调用 | 行为 |
|---|---|
| `Rest(0)` 或负数 | 返回 `Raw`，保留内部原文 |
| `Rest(1)` 等正数 | 从对应下标起，用一个空格连接已解析的 `Parts` |
| 正数越界 | 返回空字符串 |

例如参数为 `"长 安"  "角色 名"`，`Rest(0)` 返回带引号及两个分隔空格的原文，`Rest(1)` 返回 `角色 名`。因此 `Rest(1)` 不能被当作未经解析的原文切片。以下回调处理一个带引号的名称和剩余查询文本；缺少名称时返回错误，不增加多余参数拒绝规则。

```go
err := backend.OnCommand("查询", func(ctx context.Context, event *moemoe.MessageEvent, input moemoe.CommandInput) error {
    args, err := moemoe.ParseArgs(input.Raw)
    if err != nil {
        return err
    }
    name, ok := args.Get(0)
    if !ok || name == "" {
        return errors.New("缺少名称参数")
    }
    _, err = event.SendText(ctx, name+"："+args.Rest(1))
    return err
})
if err != nil {
    return err
}
```

`testdata/args.json` 保留实际 Python `Args` 和 `shlex.split` 的 45 组执行结果及源码哈希。37 组合法输入用于核对拆分、空参数、取值、转义、空白与剩余文本；8 组错误输入按用户确认的规则验证严格报错。Go 测试读取固定样本，不依赖 Python。新增本地命令回归覆盖带引号整数、缺参、空参数、语法错误不发送消息，以及 `Rest(0/1/2)` 的文本回复。

`gofmt -l .` 无输出，`go test -timeout=30s ./...`、`go vet ./...`、`go mod verify` 和 `git diff --check` 通过。全量回归也保留了原有 raw 命令及 UID 忽略未闭合引号参数的行为，新增解析器没有在命令分发前强制拒绝正文。

第 8.2 步不涉及共享状态或连接并发逻辑，未重复竞态检测；MSVC 工具链限制仍未解决。未访问真实 QQ 接口或修改 seasun。第 8.3、8.4 步的后续完成情况见第 20、21 节。

## 20. 第 8.3 步三类消息、to_me 与权限

2026-11-25 用户明确确认：本步一并接入群 @、普通群和私聊消息，允许统一事件接口，并同步调整调用、测试及文档。已核对 Python `moemoe 0.0.8` 的 `Event.text/to_me/role/is_group/scene/user_openid`、`Moemoe._execute`、`Command`、`permission.py` 和会话键；seasun 的 `on_command` 默认 `GROUP`，实际命令使用 `GROUP & SUPERUSER`、`PRIVATE & SUPERUSER`，业务管理员检查使用 `SUPERUSER | GROUP_ADMIN`。业务群授权与数据库检查仍留在调用方。

公开类型已直接统一，不保留重复实现或旧名类型别名：

| 原类型 | 当前类型 |
|---|---|
| `GroupAtMessage` | `MessageEvent` |
| `GroupMessage` | `MessageData` |
| `GroupMessageAuthor` | `MessageAuthor` |

命令、事件回调、会话匹配及 `Session.Wait` 的事件参数或返回值都改为 `*MessageEvent`，现有字段和方法保留。`Type` 是原始 `payload.t`；`OnMessage` 接收三类消息，`OnGroupAtMessage` 仍只接收群 @。其他事件继续忽略，不自动视为私聊消息。

`Text()` 统一供命令匹配使用；`Role()` 只读 `author.member_role`，角色缺失不补为 member。发送者按 `id → member_openid → user_openid` 取首个非空值。缺失、null 等精确语义仍保留在原始 `Payload`，便捷字段的空字符串不表示上游一定发送了空值。

`ToMe()` 沿用 Python：

| 消息类型 | 判断 |
|---|---|
| `GROUP_AT_MESSAGE_CREATE` | true，即使正文中没有提及或尚未 ready |
| `GROUP_MESSAGE_CREATE` | 已知机器人 OpenID，且原始正文包含精确 `<@id>` 或 `<@!id>` |
| `C2C_MESSAGE_CREATE` | true |

昵称不影响 `ToMe()`。普通群消息的机器人 OpenID 未知时为 false；即使关闭命令的 ToMe 要求，也不会在未知身份时擅自删除普通群或私聊正文中的其他提及。

`RegisterCommand(Command{...})` 同时注册主名、别名、处理函数及访问条件，注册冲突的原子性与原接口一致。`OnCommand` 和 `OnCommandWithAliases` 仍可用于无需独立访问条件的命令，三类消息均可触发它们，不再隐含“仅群 @”的限制。需要限制群聊的调用方应使用 `Permission: moemoe.Group`。

```go
if err := backend.SetSuperusers([]string{"operator-test"}); err != nil {
    return err
}
toMe := false
if err := backend.RegisterCommand(moemoe.Command{
    Name:       "管理回声",
    Aliases:    []string{"管理复述"},
    ToMe:       &toMe,
    Permission: moemoe.Group.And(moemoe.Superuser.Or(moemoe.GroupAdmin)),
    Denied:     "无权使用此命令",
    Handler: func(ctx context.Context, event *moemoe.MessageEvent, input moemoe.CommandInput) error {
        _, err := event.SendText(ctx, input.Raw)
        return err
    },
}); err != nil {
    return err
}
```

示例中的标识和拒绝文案均由调用方提供，不是框架内置值。访问配置规则如下：

- 新服务的 ToMe 默认值为 true；`SetCommandToMe(bool)` 只影响之后注册的命令。`Command.ToMe == nil` 采用注册时默认值，非 nil 时复制所指的布尔值。注册后修改该指针、别名列表或配置结构不会改动已注册命令。
- `Command.Permission == nil` 不检查权限。权限检查是同步函数 `func(*MessageEvent, []string) bool`；不需超级用户列表的自定义函数可忽略第二个参数。它在命令 goroutine 中、服务锁外执行，普通消息读取和回执分发不会被它占用。
- `SetSuperusers` 复制列表，默认为空，替换后影响后续权限检查。每次传给自定义权限的列表也是副本；框架不硬编码任何管理员或读取业务配置。谓词内自有的共享状态由调用方同步。
- 先匹配命令，再判断 `to_me && IsGroup() && !ToMe()`，之后检查权限。ToMe 不通过一律静默；权限不通过时仅在 `Denied` 非空时按原文发送一条文本。空文案静默，不执行命令，不换前缀重试其他命令。
- 主名、静态别名和动态别名共用同一命令和访问条件。拒绝发送失败保留命令名和原始调用错误，在消息回调边界记录一次；权限函数 panic 记录原因与堆栈，不继续执行命令或发送拒绝文案。

内置权限与 Python 对应：

| Go 权限 | 规则 |
|---|---|
| `Everybody` / `Nobody` | 恒允许 / 恒拒绝 |
| `Group` / `Private` | `IsGroup()` / `!IsGroup()` |
| `GroupOwner` | `member_role == "owner"` |
| `GroupAdmin` | `member_role` 为 `owner` 或 `admin` |
| `Superuser` | `UserOpenID()` 精确属于本次超级用户列表 |

`And`、`Or` 保留从左至右短路，`Not` 取反。角色比较区分大小写，缺失或未知角色不自动获得权限；超级用户也不自动绕过其他谓词，组合由命令指定。

文本、URL 图片和 Markdown 复用同一发送实现，群聊使用 `/v2/groups/{group_openid}/...`，私聊使用 `/v2/users/{UserOpenID()}/...`，消息凭据、原连接归属和错误语义不变。会话键包含原连接、scope、场景类型和目标，user 范围再包含发送者；同群的群 @ 与普通群消息可以接续，群和私聊即使标识相同也隔离。会话仍先于命令与普通回调消费消息，不额外套用命令权限。

`testdata/permissions.json` 保存本机 Python 实际执行的 57 组事件与权限结果、24 组命令结果，以及 `event.py/command.py/app.py/permission.py` 的 SHA-256。输入使用虚构标识，发送用本地记录对象代替；未访问网络、凭据、数据库。Go 测试使用固定 JSON 和本地 WebSocket，不依赖 Python。另有回归覆盖配置快照及更新、权限短路与检查顺序、三类回调隔离、无效新增字段、普通群和私聊的三种回复路由、重连绑定、跨类型会话消费及关闭。

按铁律检查了命名、单一解析与分发实现、字段原文、调用与连接归属、共享状态锁范围、错误与 panic 边界、业务职责、示例和文档；未引入运行依赖。`go test -timeout=30s ./...`、`go vet ./...`、`go mod verify`、`git diff --check` 通过，`gofmt -l .` 无输出。原有 45 组参数样本及 33 组 UID 对照保留通过。

再次尝试 `go test -race -timeout=30s ./...`，MSVC `cl.exe` 仍因 `/Werror` 报 D8021 而无法构建，竞态检测未运行。未验证真实 QQ 收发、普通群消息订阅权限或私聊富媒体的平台展示；未修改 Python seasun、robot 或线上配置。第 8.4 步正则和 `Invoke` 后续单独实现，见下节。

## 21. 第 8.4 步正则匹配与 Invoke

2026-11-25 用户明确同意将命令回调第三个参数统一为 `CommandInput`，同步修改全部调用、测试和文档。已核对 Python `moemoe 0.0.8` 的 `Registry.parse`、`Moemoe.invoke/_execute`，以及 seasun 的续费、管理、兑换、物品和阵法/宏查询正则。`plugin/message.py`、`plugin/word/content.py`、`plugin/context/content.py` 的实际用法还需要只读命令匹配，现提供 `MatchCommand` 与自动分发共用同一份匹配实现。

回调现在使用 `func(context.Context, *MessageEvent, CommandInput) error`，适用于 `Command.Handler`、`OnCommand` 和 `OnCommandWithAliases`。旧的第三参数 `raw string` 直接改为 `input moemoe.CommandInput`，原文从 `input.Raw` 读取；没有保留两套回调接口。`examples/seasun.Identity` 已同步修改，仍忽略输入。

| 输入来源 | `input.Raw` | `input.Match` |
|---|---|---|
| 名称或别名触发 | 命令名之后、去除首尾空白的参数文本 | nil |
| 正则触发 | 整个匹配片段去除首尾空白，不是整条消息或匹配后的剩余文字 | `*regexp2.Match` |
| `Invoke` | 显式传入的 text 去除首尾空白 | nil |

以上路径都不自动执行 `ParseArgs`。需要引号解析时显式调用 `ParseArgs(input.Raw)`，第 8.2 步的严格错误规则不变。只使用原文或捕获组的命令不会因无关的未闭合引号而被框架提前拒绝。

### 匹配与注册

`RegisterCommand` 新增 `Patterns []string` 和 `PatternTimeout time.Duration`。正则在注册时编译并复用，后续修改传入切片不改变命令。任一正则语法错误、时限无效、主名或静态别名冲突，整次注册失败，不留下部分名称或正则。

匹配顺序保留 Python 行为：

1. 去除正文首尾空白；最初就是空正文时直接未匹配。自动分发先使用 `event.Text()` 处理机器人提及，`MatchCommand` 则直接使用调用方传入的文本。
2. 按既有规则移除首个昵称及紧随分隔符。此时剩余文本即使为空，仍可被空正则匹配。
3. 按前缀顺序查找精确主名和别名；所有名称匹配都优先于任何正则。
4. 名称均未命中才搜索正则：命令注册顺序优先，其次为命令的 `Patterns` 列表顺序。搜索的是移除昵称后的完整正文，前缀仍保留；采用 search，只有模式本身的锚点才限制位置。先注册的模式优先，不跨模式比较匹配位置。
5. 第一个匹配结果确定命令；之后按既有顺序检查 ToMe、权限并执行。被拒绝时不尝试其他命令或正则。正则运行失败也直接返回错误，不当作未匹配继续搜索。

`MatchCommand(ctx, text)` 返回 `(主命令名, CommandInput, error)`。未命中时名称为空、输入为零值；只匹配，不检查权限、执行回调或发送消息。seasun 中“判断是否是命令，再决定是否执行普通聊天”的逻辑可在调用方这样接入，`echo` 使用第 15 节的注册方式：

```go
if err := backend.OnMessage(func(ctx context.Context, event *moemoe.MessageEvent) error {
    name, _, err := backend.MatchCommand(ctx, event.Text())
    if err != nil {
        return err
    }
    if name != "" {
        return nil
    }
    return backend.Invoke(ctx, event, "echo", event.Text())
}); err != nil {
    return err
}
```

### 正则语法、时限与捕获

seasun 的续费等正则实际包含正向前瞻，Go 标准库 `regexp` 不支持该语法。本步选用 [regexp2 v1.12.0](https://github.com/dlclark/regexp2/tree/v1.12.0) 的默认语法，不自动转换 Python 表达式或切换引擎。此版本最低 Go 1.13，无传递模块依赖，保留本项目 Go 1.23 的声明；v2 需要更高的 Go 版本，本步没有升级工具链。许可证原文保留在 `LICENSE.regexp2`。

下表是已用 Python 实际结果核对的迁移写法，不代表支持全部 Python `re` 语法：

| 原 Python 写法 | 本步 Go 写法 |
|---|---|
| `(?P<month>[0-9]+)` | `(?<month>[0-9]+)` |
| 严格结束锚点 `\Z` | `\z`；regexp2 的 `\Z` 允许末尾换行之前的位置，语义不同 |
| Unicode 空白 `\s` | `[\s\x1c-\x1f]`，补齐这些已核实的 Python 控制空白 |
| `(?ai)\AM[A-Z0-9]{11}\Z` | `\A[mM][A-Za-z0-9]{11}\z`，显式保持兑换码的 ASCII 大小写范围 |

`input.Match.String()` 是完整匹配原文，未做 `Raw` 的首尾空白裁剪。`GroupByName("month")` 读取命名组；组不存在时为 nil，已定义但未参与匹配的组 `Captures` 为空，参与匹配的空字符串组则保留捕获记录。`Index/Length` 使用 rune 索引，基于移除昵称后的匹配正文；不能直接作为原始 UTF-8 字符串的字节下标。编号组遵循 regexp2，自身的命名组编号规则不保证与 Python 相同，已有业务捕获使用命名组。

配置 `Patterns` 时，调用方必须给出正的有限 `PatternTimeout`，例如 `time.Second`；它是每个模式的一次搜索时限，没有框架默认值，也不是整条消息的总时限。引擎约每 100ms 检查超时，不能当作精确的毫秒截止时间。搜索在命令回调任务中、服务锁外执行，不占用 WebSocket 读取循环。

引擎不支持 context 中断正在进行的搜索：框架在每次搜索前后检查 ctx；取消后，当前搜索结束或超时才返回取消原因，不开始后续模式或执行命令。因此关闭等待可能包含当前一次正则搜索的时间。没有用额外 goroutine 把未结束的搜索遗留到后台。引擎的共享超时计时器按其自身的到期空闲规则退出；服务关闭不调用影响其他实例的全局计时器停止接口。

正则运行错误返回 `*PatternMatchError`，包含主名、从 1 开始的模式序号，并保留原始错误供 `errors.Unwrap/As` 处理。其 `Error()` 隐去 regexp2 超时原因附带的完整输入正文；原始 `Err` 仍包含正文，调用方不要直接将它写入日志。context 取消或超时可用 `errors.Is` 判断，依赖自身的匹配超时保留原始原因文本。自动分发中的错误沿用消息回调边界记录一次。

下面只演示读取月份并回复数字，不包含续费业务；使用 `context`、`errors`、`fmt`、`strconv`、`time` 和 `moemoe`：

```go
err := backend.RegisterCommand(moemoe.Command{
    Name: "续费", Aliases: []string{"充值", "在线充值"},
    Patterns: []string{`\A(?:续费|在线充值|充值)(?<month>[0-9]+)(?=[\s\x1c-\x1f]|\z)`},
    PatternTimeout: time.Second,
    Handler: func(ctx context.Context, event *moemoe.MessageEvent, input moemoe.CommandInput) error {
        var text string
        if input.Match != nil {
            text = input.Match.GroupByName("month").String()
        } else {
            args, err := moemoe.ParseArgs(input.Raw)
            if err != nil {
                return err
            }
            first, ok := args.Get(0)
            if !ok {
                return errors.New("缺少月份参数")
            }
            text = first
        }
        month, err := strconv.Atoi(text)
        if err != nil {
            return fmt.Errorf("月份参数格式错误: %w", err)
        }
        _, err = event.SendText(ctx, strconv.Itoa(month))
        return err
    },
})
if err != nil {
    return err
}
```

`续费12 后续文字` 的匹配片段是 `续费12`、月份组是 `12`；`/充值 "12"` 则通过别名匹配，`Match == nil`，由回调主动解析参数。已注册正则保证该命名组存在，所以示例不再重复校验组定义。

### 直接调用

`Invoke(ctx, event, name, text)` 按精确主名或别名同步调用。名称不裁剪，也不移除前缀、昵称或尝试正则；静态注册的空别名、含空白别名仍可被精确查找，动态别名继续按既有规则拒绝这些值。未注册时返回可由 `errors.Is(err, moemoe.ErrCommandNotFound)` 判断的错误。空事件明确报错。

`Invoke` 共用自动分发的执行函数，保持原事件、当前操作的 ctx、ToMe、权限、拒绝文案和原连接归属。它不会绕过权限，不继承外层正则捕获，也不重新处理正文中的提及。回调仍自行发送消息并返回 error，错误保留命令名及原始原因；没有移植 Python 的“返回任意值后自动回复”机制。

在事件或命令回调中调用时传入该回调的 ctx，嵌套调用随现有任务一起取消、等待并由同一边界记录失败或 panic。`Invoke` 本身不新建任务、不单独捕获 panic、不重复写日志；在回调之外直接调用时，context、错误处理及调用结束由调用方负责，不能把它当作后台任务提交接口。

### 验证与成本

`testdata/commands.json` 保存本机 Python `moemoe 0.0.8` 实际执行的 89 组匹配、21 组 `invoke` 结果，以及两个 moemoe 和五个 seasun 源文件的 SHA-256。正则从原装饰器表达式提取，动态昵称和物品名使用虚构测试值；未导入业务入口或读取配置。每个样本同时保留原 Python 正则和明确迁移后的 Go 正则，Go 回归不依赖 Python。

样本覆盖名称优先、前缀保留、昵称移除、命令和模式顺序、前瞻、Unicode 空白、ASCII 兑换码、命名组、未参与与空捕获、搜索片段、空模式、参数不自动解析，以及精确别名调用、权限和拒绝回复。额外测试验证注册原子性、配置副本、超时和取消、拒绝后不继续匹配、嵌套错误链。三类消息经本地 WebSocket 验证捕获与 `Invoke` 回复；关闭测试验证正则触发的嵌套调用会被取消并等待退出。

在本机 Go 1.27.3、Windows amd64 下，同一最小注册/关闭程序（只同步回调签名）默认构建大小从 7,455,232 字节增至 7,882,752 字节，增加 427,520 字节，约 5.73%。这是本次功能与依赖的合计体积对照，不是所有使用方的固定增量。正则只编译一次，引擎复用编译结果和运行器；匹配输入使用 rune 切片并分配捕获结果，未测量业务负载下的内存峰值或吞吐量。构建程序、二进制和缓存均在系统临时目录。

`go test -timeout=30s ./...`、`go vet ./...`、`go mod verify`、`git diff --check` 通过，`gofmt -l .` 无输出；原有参数、权限、会话和 33 组 UID 回归均保留通过。按铁律检查了命名、单一匹配/执行逻辑、锁范围、context、错误传播、协议和连接归属、业务边界、调用方及文档。

已尝试 `go test -race -timeout=30s ./...`，仍因 MSVC `cl.exe` 的 `/Werror` 报 D8021 无法构建，竞态检测未运行。未验证真实 QQ 收发、线上部署或全部 Python `re` 语法兼容；未修改 Python seasun、robot、正式配置或数据库。

## 22. Python 能力对照与后续迁移计划

核对日期：2026-11-25。本轮先重读 `AGENTS.md`，再通读本机 Python `moemoe 0.0.8` 的 12 个 `.py` 文件，对照当前 Go 源码、公开接口和 seasun 调用点，并查阅相关 robot 协议源码。用户明确选择“先整理清单和顺序”，本轮仅更新本文，不新增运行代码。

以下“未迁移”指尚无对应的 Go 高层能力；已有 `Call` 能透传请求或 `Payload` 保留原文的地方单独说明。计划中的名称描述功能范围，不承诺尚未设计的 Go API。

### 已完成的范围

| Python 能力 | 当前 Go 对应 | 边界 |
|---|---|---|
| WebSocket 接入、身份、同 ID 替换、断线清理 | `Server`、`connection` | 连接管理已实现；连接钩子另列缺口 |
| `Bot.call/settle`、调用失败与超时 | `Server.Call`、`MessageEvent.Call`、`Result`、`CallError`、context | Go 保留原始 JSON 回执，不复制 Python 将非对象响应折成空字典的行为 |
| `ready` 身份更新 | `BotInfo`、事件身份快照 | `gateway` 状态告警尚未接入 |
| 三类消息、正文清理、身份与权限 | `OnMessage`、`OnGroupAtMessage`、`MessageEvent`、`Permission` | 只接入群 @、普通群、私聊，其他 QQ 事件当前被忽略 |
| 名称、别名、昵称、前缀、参数、正则、`invoke` | 命令注册、`CommandInput`、`ParseArgs`、`MatchCommand`、`Invoke` | 按第 8.2、8.4 步确认的差异实现；命令表查询不等于正文匹配，见下表 |
| 独立文本、URL 图片、独立 Markdown | `SendText`、`SendImage`、`SendMarkdown` | 群聊和私聊均可用；尚无组合消息 |
| 会话捕获、等待、提问与清理 | `Capture`、`Wait`、`Close`、`PromptText` | 非文本提问可先 Capture，再发送并 Wait；无须为 Python 异步迭代语法另造接口 |

### 剩余能力清单

| 项目 | Python 依据 | Go 现状、调用依据与安排 |
|---|---|---|
| 引用索引与被引用消息 | `event.py:107–139` 的 `msg_idx/ref_msg_idx/quoted` | 原文在 `Payload`，尚无读取接口。seasun `plugin/common.py:122` 从 `event.quoted` 取图；优先补齐 |
| 引用气泡回复 | `event.py:177` 的 `reply` | 当前三种发送方法不设置 `message_reference`；低层 Call 可手工设置。先补文本引用，组合消息完成后复用其发送流程 |
| 文本、提及与消息组合 | `message.py:13–253` 的 `Segment/At/Message.build` | 没有组合入口、成员提及或 @ 全体能力。`plugin/created/roulette.py` 实际组合 At 与文字，`plugin/request/content.py` 实际组合 Markdown 与图片 |
| 原始消息请求体 | `message.py:254` 的 `coerce`、`bot.py:188` 的 `deliver` | Call 已接受任意 JSON 请求体；缺的是消息层的统一发送、凭据合并和多条结果。不单独复制 Python 动态类型转换器，随组合发送核对需要 |
| 原生按钮 `Keyboard` | `message.py:115`、`:224` | 未实现模板 ID、自定义 rows 及与 Markdown 合并的消息字段。当前检索未见 seasun 直接构造 Keyboard；按需后置 |
| URL 语音、URL 文件与通用媒体转存 | `message.py:72/85`、`bot.py:117` | 图片转存已在 SendImage 内实现；语音、文件名及相应类型未接入。seasun `outgoing.py` 仅将 Voice/File 作为媒体类型识别，未找到直接构造调用；分别后置 |
| Markdown 图片素材上传 | `bot.py:146` 的 `upload_image` | 未实现 prepare → HTTP PUT → complete。与现有公网 URL 图片转存不同；本次未找到 seasun 调用，独立后置 |
| 通用 QQ 事件订阅 | `app.py:171/372` 的 `on_event` 与分发 | 当前只分发三类消息，无按任意事件名或全收的订阅入口。seasun `plugin/request/__init__.py` 使用三种群通知，属于明确缺口 |
| 通知回复凭据 | `event.py:149` 的 `credential` | 当前回复只用消息 `d.id` 作为 msg_id；尚无通知事件的 event_id 回复。随已核实通知接入，不伪造消息 ID 或发送者 |
| 机器人查询与连接句柄 | `app.py:133` 的 `bot`、`bots`，`Bot` | 已有事件内身份快照和按 botID 的低层 Call，但没有列出机器人、读取当前身份和取得绑定连接句柄的公开接口。seasun 广播、登录统计、推送、支付回调均读取 `driver.bots` |
| 不依附当前消息的发送 | `bot.py:236` 的 `send` | 没有群/用户发送的高层入口；Call 已可手工发送。`plugin/sockets/config.py:227`、`plugin/renewal/content.py:176`、`plugin/word/content.py:177` 有实际用法 |
| 命令注册信息查询 | `command.py:141/164/167/228` 的 `names/len/iter/get` 与前缀、昵称属性 | 匹配和调用已完成，但没有对应的只读查询。`plugin/models/__init__.py:135–144` 读取昵称、前缀并精确查名。优先只补真实需要的查询；迭代、数量、doc 元数据尚无直接业务需要，不默认一起增加 |
| 自定义错误处理 | `app.py:47/241/514/530` 的 `Failure/on_error` | 当前错误与 panic 会在回调边界记录，但无用户错误钩子。seasun `common.py:776` 使用统一错误处理；UID 示例只是局部调用方处理，不等于框架已支持 on_error |
| 应用启动、关闭钩子 | `app.py:223/232/281` | 调用方初始化和 Server.Close 已有；Python 式可注册钩子没有。seasun `common.py:619/638` 需要统一资源流程，后续单独确定是否需要库级钩子及启动入口，不接管进程 |
| 用户后台任务托管 | `app.py:492`、`bot.py:263/273` | 框架内部回调已随连接清理，但调用方还不能提交独立存活的应用级或连接级任务。seasun `Driver.task/cancel` 使用相同归属规则，游戏计时、支付提醒、推送均有调用 |
| 机器人连接/断开钩子 | `app.py:205/214/322` | 未开放。当前 seasun 未找到直接注册；依赖连接句柄与任务归属，后置于这些基础能力 |
| 网关断开状态告警 | `app.py:413` 的 `gateway` 分支 | 当前 Go 仅处理 ready，忽略 gateway；Python 对 up 为 false 记录原因。单独补此行为，不把网关状态当成应用端 WebSocket 断线 |
| 定时任务 | `scheduler.py` | 没有调度组件。Python 只是包装 APScheduler 3；seasun `plugin/scheme/__init__.py` 实际使用 cron、时区和 misfire 宽限。待生命周期稳定后单独选接入方案，不自行实现完整调度框架 |
| 会话容量配置、便捷默认值 | `app.py:91`、`session.py:142/149` | Go 容量固定为 1000，scope/timeout 显式传入。属于已记录范围差异，不是会话未实现；未看到需要改容量的调用，不为对齐构造参数提前增加配置 |

这里的缺口不包含装备、授权、支付业务、数据库、业务 HTTP 路由内容、截图、模板、COS、推送文案和 Markdown 兼容转换；这些继续由使用方负责。

### 三处需要保留的事实与决策边界

**组合顺序不能凭消息段的位置猜测。** Python `Message.build` 汇总所有文本/提及/Markdown，再组合媒体请求；所有媒体转存完成后，`Bot.deliver` 才按构建结果依次发送。seasun `PlainMessage.build` 对多媒体另外分组，两个实现的结果不同。本轮用原始定义和本地模拟 upload 实际核对：

| 输入：文字“前” → 图 A → 文字“中” → 图 B → 文字“后” | 构建结果 |
|---|---|
| Python moemoe `Message` | 图 A 带正文“前中后” → 图 B |
| seasun `PlainMessage` | 图 A 带正文“前” → 图 B 带正文“中” → 纯文本“后” |

后续 12.2 以框架原实现作为对照，seasun 的业务分组单列；若要改成另一种顺序，先明确说明差异并确认。多条发送的回执和中途失败如何通过 Go 返回，也在该步确定，不能吞错、假成功或失败后继续发送。

**昵称差异已在后续 Python 环境修正。** 本轮对照的 Python `moemoe 0.0.8` 中，`Event.username` 只取 `author.username`；当前 robot `wire/frame.go:34–75` 对三类消息将 username 转成 nickname，并删除 username；Go 已按实际协议暴露 `Author.Nickname` 和 `MemberNickname`。本轮用仅含 nickname 的虚构消息执行 Python，`event.username` 确实为空。后续按用户要求完成第 23 节的 `0.0.9` 环境更新，显示名依次读取群名片、个人昵称及旧事件的 username。后续 Go 业务迁移须按实际使用的 Python 版本核对显示名策略，不要求 robot 改回字段。

**模板中的“按钮”不等于 Keyboard。** seasun `Driver.md` 在 `common.py:405` 只渲染模板并返回 Markdown，没有构造原生 Keyboard。故当前 Markdown 模板内容可继续由调用方生成，不能将其误列为“必须先迁移 Keyboard 才能发送”的依赖。

### 后续执行顺序

每一行是一个独立小步：完成实现、相关调用、测试和文档，再交付该步。进入下一步前重新读铁律和本步来源；发现确需变更既有公开接口、协议或已确认规则时，先给出具体影响和方案。表中功能均未在本轮实现。

| 步骤 | 本步范围 | 验收重点与停止边界 |
|---|---|---|
| **11.1** | **读取引用索引与被引用消息**：msg_idx、ref_msg_idx、quoted 原文 | 对照 `event.py:107–139`；覆盖无引用、无匹配、首个匹配及原文保留。只补读取，不发消息、不做业务取图和 URL 补全，不改昵称语义 |
| **11.2** | 文本引用回复 | 区分消息凭据 d.id 与引用索引；覆盖显式目标、默认 msg_idx、无索引时按 Python 行为不显示引用、取消与发送失败。复用现有文本发送，不先接入组合/媒体 |
| **12.1** | 文本与 At 的组合 | 验证多个文本/提及的拼接、成员与群内 @ 全体、私聊 @ 全体报错。保留现有 SendText 契约，不引入昵称替换或自动文案 |
| **12.2** | 将已支持的 Image、Markdown 接入组合消息 | 单独核对文本与首图、Markdown 与媒体、多图顺序、转存完成后发送、失败停止与结果返回；同步让引用回复复用该发送流程。清理被替代的重复实现，不夹带 Voice/File/Keyboard |
| **13.1** | 通用事件订阅和原始载荷分发 | 覆盖指定事件名/全收、三类消息回归、会话消费顺序与回调生命周期；不把通知硬解为 MessageData，不重复执行消息回调 |
| **13.2** | 已有业务使用的三种群通知及 event_id 回复 | 只核对 GROUP_ADD_ROBOT、GROUP_JOIN_REQUEST、GROUP_MEMBER_ADD 的所需字段与凭据；补充经协议/脱敏样本确认的测试。业务审核、欢迎语、群授权不进入核心库；其他通知不顺带建模 |
| **14.1** | 机器人查询、身份快照和绑定连接的调用句柄 | 先确定公开接口，验证无连接、多连接、按 ID 查询、ready 前后快照、同 ID 替换与旧句柄不能借新连接调用。共享身份读取要同步，不能公开可变内部 map |
| **14.2** | 无事件上下文的群/私聊发送 | 复用已实现的发送与消息构造；使用明确机器人和目标，不编造 msg_id。保留 Python 的 passive:auto，由 robot 决定是否借到凭据，不强制当成主动消息、不增加离线补发 |
| **15.1** | 必要的命令只读查询 | 依据表情包入口补精确查名及所需配置读取；主名/别名一致，返回副本，支持并发注册查询。保留 MatchCommand 的正文匹配含义，不混入业务帮助文档系统 |
| **16.1** | 失败上下文与错误钩子 | 对照 Failure/on_error；返回原错误，关联事件与操作，panic 保留堆栈，钩子失败不递归上报，正常取消不刷故障日志。群提示仍由调用方决定 |
| **16.2** | 应用级初始化与关闭流程 | 先核对调用方直接初始化是否已足够；确需可注册钩子时再设计显式入口。验证启动失败、已建资源收尾、关闭顺序与幂等；不在 init 启动、不接管信号或 os.Exit |
| **16.3** | 有归属的后台任务 | 分清连接级与应用级的 context、取消与等待；覆盖回调返回后仍需存活的任务、断线/重连/关闭及失败处理，不使用无界后台 goroutine |
| **16.4** | 机器人连接与断开钩子 | 复用 14.1、16.1–16.3。Python connect 在连接建立时调度，不等待 ready；disconnect 在该连接任务清理后调度。核对重连与关闭，不把连接钩子当作 ready 钩子 |
| **16.5** | gateway 状态帧告警 | 核对 `robot` 帧的 up/reason，迁移 Python 对网关断开的告警；不结束应用端连接、取消无关请求或增加重试 |

按需后置，不要求前面的主线等待这些功能：

| 步骤 | 本步范围 | 开始前与验收要求 |
|---|---|---|
| **17.1** | 原生 Keyboard | 有实际接入需求后，分别验证模板 ID、自定义 rows 二选一、只能一个 Keyboard、与 Markdown 组成一个请求；不同时实现按钮互动事件业务 |
| **17.2** | URL Voice | 复用媒体流程，仅补已核实 file_type=3 及独立/组合发送，验证转存失败停止 |
| **17.3** | URL File | 在已完成媒体路径上补 file_type=4 和原样 file_name，单独核对请求、顺序、回执与错误 |
| **17.4** | Markdown 图片素材上传 | 单独核对 prepare、预签名 PUT、ETag、complete 和 HTTP 客户端归属；本地模拟服务覆盖每阶段失败和取消，不与 COS/截图混在一起 |
| **18.1** | 定时任务接入方案与最小用例 | 以 seasun 的 cron、Asia/Shanghai、misfire 用法为依据，比较调用方直接调度与可选库接入；方案明确后仅接一个任务验证启动/关闭，不把 APScheduler 的所有 API 搬进核心 |
| **19.1** | 下一项真实调用方对照 | 主线能力完成后，从 seasun 只选一个用到本轮新增能力的入口做独立示例和 Python 对照，再决定下一项业务接入；不同时迁移整套 seasun |

13.2 的通知字段、17.1/17.4 的平台请求能力若还缺协议依据或脱敏样本，在对应步骤查证后再实现；这里只确认源码中存在该能力，不将本轮静态核对视为真实平台验收。

### 不按 Python 形式复制的部分

- `route/asgi/run`：当前 Server 已是 `http.Handler`，WebSocket 路径、同端口 HTTP 路由、监听和进程生命周期由调用方用 `net/http` 组合。业务路由处理器尚未迁移，但框架不缺一个新的 HTTP 路由器。
- `load_plugins`：Python 扫目录 import 的机制不照搬；Go 使用显式导入和注册，初始化仍由调用方统一执行，不用 init 偷跑网络或业务任务。
- `setup_logging/logger/message_digest`：当前使用 `slog` 和原始定位字段。Python 的文件轮转、全局日志拦截、摘要 ID、完整正文日志都不是当前已确认需求；不另造日志系统。
- Python 命令返回值自动发送、`Args.int` 转换失败给默认值、引号错误回退：保持前面已确认的 Go 契约，显式回复、显式解析和明确错误。这些不重新列为待迁移缺陷。
- 运算符重载、异步迭代、反射适配不同参数数量、任意对象 `coerce`：迁移所需行为，不追求 Python 语法接口一一对应。通用会话提问可用已有 Capture/发送/Wait 完成，不为一层转调增加接口。
- 全量 Python 正则兼容：继续使用第 8.4 步明确的 regexp2 语法与时限，不建设 Python 正则翻译层；未见实际需求的配置、Command.doc 和可变注册对象不提前开放。

### 本轮检查与限制

本轮核对时本机安装版本与 seasun 依赖均为 `0.0.8`；通读上述 12 个源码文件并核对 Go 公开接口、关键实现及实际调用点。额外在 Conda seasun 环境执行了原 `Message.build`、仅提取类定义的 `PlainMessage.build` 和 Event.username，对照组合顺序与昵称差异；所有输入均为虚构标识，upload 用本地对象记录，不导入 seasun 业务入口、不访问网络、凭据或数据库。

本轮只检查文档内容、来源与引用，不重复 Go 测试，也不把上一轮测试记录当成本轮新验证。现有 `-race` 工具链限制仍见第 21 节；计划中的能力、真实 QQ 收发、线上服务切换均未在本轮实施或验收。

## 23. Python seasun 昵称读取修正（2026-11-25）

用户要求修正第 22 节发现的昵称问题。再次核对时，`D:/萌萌/moemoe` 的 `0da32bc` 提交已包含 `0.0.9` 修复、回归测试和安装包，seasun 的 `requirements.txt` 也已声明 `moemoe==0.0.9`；实际 Conda 环境仍为 `0.0.8`。这些源码与依赖声明是本次工作前已有的内容。

已使用本地 `dist/moemoe-0.0.9-py3-none-any.whl` 离线更新 Conda `seasun` 环境，只安装该包，不更新其他依赖。`event.username` 继续作为显示名接口，按现有 `0.0.9` 实现依次读取 `author.member_nickname`、`author.nickname`、旧事件的 `author.username`，均为空时返回空字符串。seasun 的 12 处业务调用无需调整，Python 框架源码和 Go 实现均未修改；seasun README 的两处旧版本说明及昵称接口说明已同步。

验证：先复现安装版 `0.0.8` 对仅含 nickname 的事件返回空字符串，再核对 wheel 与本地源码的 13 个包文件完全一致。直接加载该 wheel 执行全部 230 项 Python 回归测试，通过；首次沙箱内执行因临时目录权限产生错误，获准在沙箱外重跑后通过。安装后从 Conda 的实际 site-packages 导入，确认版本为 `0.0.9`、包文件与已验证 wheel 一致；三类消息的 24 组检查覆盖个人昵称、群名片优先、空或 null 群名片、旧字段、缺失字段及原始载荷不变，全部通过。

本次未导入 seasun 业务入口、未访问真实 QQ 或业务数据库、未重启服务。已经运行的 Python 进程需要重启后才能加载新版。Go 仅更新本文，不重复运行 Go 测试；既有 `0.0.8` 对照样本不改写为新版本结果。

## 24. seasun Go 业务迁移计划（2026-11-25）

用户要求“先排好迁移顺序”，并强调“分多次迁移”。已整理 [SEASUN_MIGRATION.md](D:/萌萌/GoBot/SEASUN_MIGRATION.md)，本轮仅交付计划，未开始业务实现。

静态扫描 Python seasun 的 50 个 plugin 源文件，发现 278 处静态主命令注册、13 个业务子包；核对 3 类群通知、28 类上游推送、8 个定时计划及主要公共依赖。当前 README 的 277 条命令说明不是本次源码清单；动态别名及实际运行加载结果未计入静态数量。

整理计划时建议先做 **S1.1：建立独立 seasun Go 模块，接通最小配置、HTTP/WebSocket、关闭和已有 UID 命令，用本地 robot 验证**。moemoe 继续作为库；用户随后指定业务目录为 `D:/萌萌/new/seasun`，铁律见第 25 节，S1.1 后续实现与本地模块名见第 26 节。整理计划阶段未创建业务模块，也未修改 Python seasun。

后续依次接数据库与授权/开关、文字查询、消息转换、截图、激活、签到/测灵根，再逐项扩展查询、其他业务、群通知、推送/定时、文档、支付及切换准备。各阶段已拆成小步，大查询/多事件队列还需细化到单个入口；每完成一个最小编号就验证、交付并停止，未经用户明确要求不连续迁移。

特别记录：签到会发放灵根额度；灵根测定依赖 Python 随机算法和目录顺序；现成截图服务接收 HTML、不渲染 Jinja；特殊激活码会导入旧群避雷名单；现有启动会迁移订单字段。这些依赖已影响计划顺序，不能在实现时省略或偷偷改行为。

本轮只做源码静态分析、文档内容和引用检查，不运行 Go/Python 业务测试，不读取真实配置、连接业务服务或改写数据。旧框架步骤保持待实施，当前主线按业务所需分别补齐，不默认先完成整个 Python 框架。

## 25. seasun Go 目录与铁律（2026-11-25）

用户指定业务目录为 `D:/萌萌/new/seasun`，要求先搬入 Python 版本的铁律再优化。目标目录原已存在且为空，已新建 [AGENTS.md](D:/萌萌/new/seasun/AGENTS.md)，以 `D:/萌萌/seasun/AGENTS.md` 为基础整理成 12 条 Go 业务规则，Python 原文件未修改。

保留 MongoDB、术语、命令参数、模板展示、明确错误、职责划分和交付自查要求。将 Python 专属的 Conda 运行、docstring、类方法、导入和全局 common 初始化约定改成 Go 工具链、文档注释、可见性及应用入口统一生命周期；本项目仅在 Python 对照时使用 Conda，独立截图项目自行管理运行环境和部署。常量规则保留单次业务值就地写的原则，允许真实复用或有协议含义的 Go const；共享映射按实际职责组织，不强制复制 member.py。

补充并明确一次一个迁移小步、moemoe 与业务的边界、context/并发、MongoDB 数据语义、独立截图、敏感配置和必要验证。迁移计划中的目标目录已同步，正式模块导入名尚未确定。

用户随后明确截图职责，并已写入 seasun Go 铁律第 5 条：**本项目负责模板加载和渲染，生成完整 HTML 后通过 HTTP 接口提交给独立截图项目；本项目不实现或执行截图，不引入或管理浏览器截图引擎及浏览器池。** 截图、图片编码和截图上传留在独立项目，本项目使用接口返回结果；迁移计划 S5 及验证边界已同步。只更新规则和文档，未调用截图接口或修改截图服务。

本次只新增铁律和更新上述文档，没有创建 go.mod、业务代码或运行配置，没有初始化 Git、启动服务或执行 S1.1。检查了章节编号、格式、引用与写入内容一致性，并确认 Python 铁律未变；纯文档操作未运行 Go/Python 业务测试。

## 26. seasun S1.1：独立程序与 UID（2026-11-25）

用户要求先读铁律，再开始第一步。本次完成 `D:/萌萌/new/seasun` 的 **S1.1**，交付后停止，没有开始 S1.2。两个项目的铁律已阅读，业务 AGENTS.md 与 Python 原铁律的 SHA-256 均保持不变。

### 实际实现

- 新建独立本地模块 `seasun`，Go 1.23.0，通过 `replace moemoe => ../../GoBot` 引用框架。仅沿用已选 `coder/websocket v1.8.15` 与间接依赖 `regexp2 v1.12.0`，没有引入新依赖或改框架接口。
- 根目录 `main.go` / `config.go` 组织 JSON 配置、监听、精确 WebSocket 路径、信号和关闭。只接入 `listen`、`access_token`、`path`、`prefixes`、`nicknames`、`to_me`；`listen` 必填，其余默认值依据 Python moemoe。示例从 Python seasun 公开配置取值，令牌为空，不读取正式配置。
- 直接注册既有 `moemoe/examples/seasun.Identity`，主名 UID、别名 uid/openid/GID/gid，Group 权限，忽略参数；不复制命令、协议、匹配或权限实现。Python 当前 UID 没有单独传入 to_me，安装版 0.0.9 的 `command` 会继承全局值；应用按相同方式设置。既有 0.0.8 对照样本的来源标签未改。
- 停机先停止 HTTP 接入，最多等待 HTTP 请求 5 秒，再关闭残余 HTTP 连接；moemoe 单独关闭 WebSocket、取消未完成回执并等待命令退出。任一关闭失败仍清理其余资源。运行失败由入口记录并退出，不写文件日志。
- 新增配置、应用集成测试、README 和 `.gitignore`；没有生成正式 `config.json`、初始化 Git、启动后台服务或进行部署。所有测试二进制、配置和暂存文件放系统临时目录。

### 已执行验证

1. 在最终业务目录运行 `gofmt -l .`，无输出；`go test -count=1 -timeout=30s ./...`、`go vet ./...`、`go build -o <系统临时目录>/seasun.exe .` 通过。`go list -m all` 确认使用 `../../GoBot` 的相对模块替换，没有临时验证路径混入项目。
2. 本地模拟 robot 覆盖路径及子路径拒绝、正确/错误令牌、缺少机器人身份、ready、全部静态别名、前缀和昵称、忽略未闭合引号/反斜杠、两种 to_me 设置、普通群与私聊拒绝、成功/失败回执、平台静默码、错误提示失败不递归，以及等待回执期间停机和释放监听端口。配置测试覆盖缺失文件、JSON/类型错误、缺少监听地址和无效路径。
3. 实际 Windows 二进制验证 `-h`、缺失配置与端口占用返回非零、启动错误不打印测试令牌；实际监听端口拒绝未鉴权握手。在独立进程组发送 Ctrl+Break，进程返回 0，端口可重新监听。
4. moemoe 的 `go test -timeout=30s ./...` 和 `go vet ./...` 通过，包含原 UID 的 33 组 Python 对照回归；没有改写框架实现。框架 `go mod verify` 返回 all modules verified。
5. 业务代码的 `-race` 测试已尝试，MSVC cl.exe 因 `/Werror` 报 D8021，竞态检测没有运行。业务 `go mod verify` 对本地模块 `moemoe v0.0.0` 报 missing ziphash；已核查其使用本地 replace，没有伪造校验文件。两个下载依赖版本与框架相同，在框架模块中校验通过。Go 遥测目录写入权限提示未影响通过的构建、测试或 vet 的退出状态。

### 保留的边界与下一步

S1.1 当时复用既有 UID 示例的连接级 context，**尚未迁入 Python `seasun.timeout` 的默认 30 秒回执超时**；不回执时继续等待，断线或停机取消。后续 S1.2 已补齐逐次文字发送与提示的超时，见第 27 节，没有使用命令总超时代替逐次调用超时。

未验证真实 QQ、正式部署或 Linux 运行，未连接 MongoDB、业务上游、截图、支付或推送，未修改 Python 项目、robot、用户配置及正式数据。截图仍严格遵守独立项目边界。S1.1 当时交付后停止，后续 S1.2 另见下节；不能将本步成功当作全部 seasun 业务迁移完成。

## 27. seasun S1.2：业务命令流程（2026-11-25）

用户要求先读铁律，实现 S1.2 并同步测试、文档与自查；随后明确同意将 UID 实现、业务测试和样本迁入独立 seasun，移除库内旧示例。修改集中在 `D:/萌萌/new/seasun`，moemoe 核心接口和运行实现没有改变，也没有执行 F16.1 或 S2.1。

### 实际实现与边界

- `command.go` 保存 UID 的主名、别名、Group 权限、用法“UID”、分组“授权”及原说明；只登记实际命令，没有新增帮助命令或文档服务。可选业务检查返回 false 时不进入命令，检查错误与命令错误使用同一流程，不预先实现数据库授权检查。
- 用法错误、业务拒绝和正常结束使用三个平坦 Go 错误类型；按 Python `on_command/package` 处理用法覆盖与空用法、Quiet、空消息，并保留 None 与空字符串的区别。没有复制 Python 的异常继承层级或预建复合消息系统。普通失败保留 error，不用 panic 控制流程。
- 命令仍按需显式使用 moemoe.ParseArgs；共享流程将此前已确认的未闭合引号/不完整转义错误回复为明确提示。UID 不解析参数，保持忽略错误格式的多余输入。
- `identity.go` 只生成身份文字；`report.go` 统一现有平台码选择、静默与最多一次失败提示。正常控制结果不记录故障，未处理错误返回框架记录一次；提示失败用 errors.Join 保留双方原因，不重发原消息、不递归提示。取消不再回复，检查取消后不执行命令。panic 继续由框架隔离并记录堆栈，本步不宣称有全局 on_error。
- 配置新增数字秒数 `timeout`，省略为 30；支持小数，0/负数立即到期，超出 time.Duration 表示范围报错。每次文字发送与错误提示独立派生当前操作的 context，保留 errors.Is 可判断的 DeadlineExceeded，不伪造 Python status=0 的 CallError。该配置不改变核心库 Call 接口或连接读取 context。
- 经确认移除 `GoBot/examples/seasun/identity.go`、`GoBot/seasun_test.go` 与原业务样本文件，保留示例目录迁移说明。业务实现、回归、原始样本和来源许可证归入 seasun，避免维护两份；33 组旧样本的字节和 0.0.8 来源标签未变。旧示例导出接口不再可用，核心 API 不变。

### 本步验证

1. 在 Conda seasun 环境使用 moemoe 0.0.9，提取并实际执行 Python seasun 的 on_command、report、tip、控制结果定义及纯文本 convert，再经实际框架执行/消息构建生成 31 组样本，保存源码 SHA-256。未导入业务初始化入口或访问数据库/网络；数据库替身被访问即失败。样本及回归覆盖 Quiet、用法默认/覆盖/缺失、提前结束、检查失败/取消、空字符串与无回复。
2. 两个最终项目目录的 `go test -count=1 -timeout=30s ./...` 和 `go vet ./...` 通过；seasun 的 `gofmt -l .` 无输出、Windows 构建与 `go mod tidy -diff` 通过。moemoe 的 `go mod verify` 通过；没有新增或升级依赖。
3. seasun 同时通过迁入的 33 组 UID 对照和新增 31 组流程对照；补充严格参数错误、检查后取消、用法提示发送失败、单次发送超时后的独立提示、提示超时保留原错误、迟到回执隔离、超时后连接继续可用及停机回归。仍只在本机模拟 robot 上验证。
4. 本步已尝试业务代码 `-race`，MSVC cl.exe 仍因 `/Werror` 报 D8021，竞态检测未执行。业务本地替换模块的 missing ziphash 是 S1.1 已记录的 Go 工具限制，本步未改模块文件或重复伪造校验；Go 遥测目录权限提示未影响通过检查的退出状态。

### 下一步

S1.2 完成后停止，下一步为 **S2.1：MongoDB 客户端与生命周期**。本步只迁移纯文本命令流程；业务状态码、复合消息、兼容转换、全局框架错误钩子仍按后续需要分步实现。没有连接真实 QQ、业务接口、数据库、截图、支付或推送，没有部署、修改正式配置、改 Python 源码或自动提交。

## 28. seasun S2.1：MongoDB 客户端与生命周期（2026-11-25）

用户要求先读铁律再做下一步。本轮阅读两个 Go 项目铁律，核对 Python seasun 的 `plugin/database.py`、启动/关闭调用、公开配置示例及 README 索引记录；只实施 S2.1，下一步为 S2.2。业务修改在 `D:/萌萌/new/seasun`，moemoe 核心代码、模块文件和 Python 项目未修改。

### 实际实现

- 新增 `database.go`，使用官方 `go.mongodb.org/mongo-driver/v2 v2.10.1`，直接返回 `*mongo.Database`，没有另建 CRUD 包装或存储接口。该依赖要求业务模块最低 Go 1.25.0，框架仍保持自己的版本要求。
- 配置新增 `mongodb`，包含必填的 uri/database，以及 username/password/auth_source；auth_source 省略为 admin。业务库独立于 URI 路径和认证库。username 非空时覆盖三个凭据字段，其余 URI 选项保留；为空时忽略独立 password/auth_source。Go 驱动在 ApplyURI 阶段校验认证方式，因此先合并凭据再交给驱动；测试覆盖特殊字符、多 IPv6 地址、URI 的 SCRAM 方式及独立账号组合。
- 与 Python 一样，在 admin 执行 connectionStatus 后才记录连接成功；记录库名和认证状态，不记录 URI、账号或密码。未认证用户列表允许为空，不将状态检查当作业务读写权限检查。错误保留底层原因、取消/超时及 MongoDB 错误码；没有业务重试或备用数据。
- `runApp` 统一持有数据库资源：初始化成功后才监听 HTTP，服务结束并等待命令退出后断开数据库。检查或监听失败也释放连接；清理使用独立 5 秒期限，保留清理错误。正常启动取消退出不当作故障，存在清理失败时仍报错。
- 同步配置示例、README 与测试。启动不创建业务集合/索引，不迁移订单；README 只记录原部署索引约束。没有创建正式 config.json、提前实现群授权、接入截图/业务上游，或修改核心库接口。

### 已执行验证

1. 使用 Conda seasun 中实际安装的 PyMongo，以 `connect=False` 验证 URI 与独立凭据优先级，以及 URI 指定 SCRAM、独立字段提供账号的组合；未导入业务入口或访问正式数据库。
2. 从 MongoDB 官方地址下载 Community 8.0.38 Windows 压缩包，在系统临时目录校验官方 SHA-256 后解压。测试自行启动绑定 127.0.0.1 随机端口、临时 dbpath 的独立进程；用虚构账号验证默认 admin、独立认证库、URI 凭据、覆盖、错误密码/认证库（code 18）及保留 URI 认证方式。测试不接受已有数据库地址。
3. 隔离库实际读写验证业务库选择、URI 默认库不被写入、BSON 缺失/null/int64 零/空字符串；初始化不建集合。验证预先取消、连接期限、取消后清理、监听占用与等待 robot 回执期间停机，并通过服务端连接数确认各次成功或失败后连接归还。
4. 最终业务目录执行 `go test -json -count=1 -timeout=90s ./...`：129 个测试及子测试通过，零失败、零跳过；迁入的 UID 和命令流程样本回归仍通过。`go vet ./...`、Windows 构建、`go mod tidy -diff` 通过，`gofmt -l .` 无输出。临时报告与二进制均在系统临时目录。
5. moemoe 的 `go test -count=1 -timeout=30s ./...` 与 `go vet ./...` 通过。本步尝试数据库/应用的 `-race`，MSVC cl.exe 仍因 `/Werror` 报 D8021，竞态检测没有运行。Go 遥测目录权限提示不影响上述成功命令的退出状态；既有本地替换模块 missing ziphash 限制未通过伪造文件规避，本步未重复该检查。

### 自查与边界

逐项核对铁律的范围、命名、职责、context、错误归属、敏感信息、数据库语义和文档真实性。业务仅变更 9 个文件，铁律与既有样本保持不变；没有生产数据写入、自动索引、历史迁移、部署或 Git 提交。数据库验证限于本地 Windows 单机 MongoDB 8.0.38，未验收生产拓扑、其他版本、Linux 或真实 QQ。下一步 **S2.2：群授权读取和业务管理权限** 尚未执行。

## 29. seasun S2.2：群授权读取和业务管理权限（2026-11-26）

用户要求先读铁律再做下一步。本轮阅读两个项目铁律，核对 Python Checks.auth / Checks.manager、调用顺序、授权字段来源以及实际安装的 moemoe 0.0.9 事件/权限实现，只完成 S2.2。

### 实际实现与范围

- 业务新增 `auth.go`。`checkAuth(ctx, database, event, doc)` 在 doc 为 nil 时按 main 查询；依次检查 robot 与当前机器人账号 ID、delete 与当前 Unix 秒数，相等即到期。保留三种原拒绝文案；必需字段缺失或 delete 无法比较时返回普通错误，数据库失败不伪装成无授权。
- `checkManager(ctx, database, event, superusers)` 直接复用框架 Superuser / GroupAdmin。超级用户、owner、admin 返回 nil 文档与 nil 错误，不查库；其他成员按 main＋robot 查询并比较 user。购买人通过时返回原 `bson.Raw`，同一命令可显式交给 checkAuth，避免重复查询；管理检查本身不判断到期或开关。调用方应以 error 为 nil 判断通过，不能以文档非 nil 作为唯一条件。
- 原文档保留未知字段和 BSON 类型；缺失/null 不补成空字符串，delete 不把字符串、日期或 Decimal128 转成秒数。按 Python 原比较保留 int32/int64/double/布尔值的行为，未改写数据。
- 新增可选 `superusers` 字符串列表配置，省略为空；初始化同步调用现有 `SetSuperusers`。配置示例、测试和业务/样本文档已更新。没有改变 moemoe 核心接口、依赖或 UID 行为；当前仍只注册 UID。本步提供共享检查，S2.3 的命令上下文、总开关与功能档位尚未实施，不设全局授权缓存。

### 已执行验证

1. 在 Conda seasun 环境提取并执行 Python 原始 Checks 和拒绝类 AST，使用实际 Event、权限及 PyMongo 4.17.0，在自己启动的临时 MongoDB 8.0.38 上生成 56 组样本。没有导入业务初始化入口、读取 config.yml 或连接正式库。首次沙箱内执行受临时目录权限限制，获准在沙箱外限定该临时实例重跑后完成；生成实例已退出，成功对照的临时 dbpath 已清理，脚本和暂存文件保留在系统临时目录。
2. `testdata/auth_checks.json` 记录来源哈希及版本。40 组检查流程验证真实查询、过滤条件、次数、结果和原文档；16 组固定时刻样本验证小数秒边界、缺失字段和 BSON 类型。覆盖购买人跨群/机器人拒绝、管理员/超管直接通过、manager→auth 复用与过期拒绝、身份字段优先级、普通错误和取消。MongoDB 索引只在隔离测试准备阶段建立。
3. 本地 WebSocket 验证授权拒绝、归属错误、到期、管理权限不足、购买人通过、Quiet 静默及数据错误只记录一次。既有 UID 和纯文本命令流程回归继续通过。
4. 最终 seasun 目录执行 `go test -json -count=1 -timeout=90s ./...`：**196 个测试及子测试通过，零失败、零跳过**。`go vet ./...`、Windows 构建、`go mod tidy -diff` 通过，`gofmt -l .` 无输出。moemoe 的完整测试和 vet 通过；业务模块文件、依赖和旧样本哈希不变。
5. 已尝试相关 `-race` 测试，MSVC cl.exe 仍因 `/Werror` 报 D8021，竞态检测未执行。Go 遥测目录权限提示未影响上述成功命令；没有重复本地替换模块的既有 missing ziphash 检查。

### 自查与下一步

按铁律检查范围、命名、复用、字段/错误语义、context、日志和文档；业务只变更 9 个文件，铁律和 Python 源码保持不变。未进行授权/激活/续费写入、生产数据迁移、自动索引、部署或 Git 提交。未验证真实 QQ、正式数据库、其他 MongoDB 拓扑或 Linux 运行。下一步为 **S2.3：总开关、功能档位及命令检查上下文**，本轮停止在 S2.2。

## 30. seasun S2.3：总开关、功能档位及命令检查上下文（2026-11-26）

本轮先读两个项目铁律，再核对 Python seasun 的 Checks、checks、on_command、switch_level、SWITCH_CONFIG 及实际调用；只实施 S2.3。业务代码在 `D:/萌萌/new/seasun`，框架只更新迁移计划和本交接记录。

### 实际实现

- `command.go` 为每次 execute 创建独立 `commandContext`，显式携带 Event、Auth、既有数据库与超级用户配置。业务 Check/Handler 接收该上下文，先执行可选 Check，再按可选 commandChecks 检查授权、总开关和功能，最后进入 Handler。nil Checks 不检查授权/开关，空 Switch 只检查授权和总开关；UID 仍使用 nil Checks。
- `checkManager(ctx, call)` 返回 `(bool, error)`，可直接作为 Check；购买人通过时把原 BSON 放入 call.Auth，管理员/超级用户直接通过时不写 Auth。`checkAuth(ctx, call)` 优先复用本次 Auth，返回校验后的原文档；共享命令流程只在成功后保存它。取消、数据库错误和原拒绝文案保持不变；没有新建全局缓存、context 值键、资源包装或后台任务。
- `switch.go` 保留总开关的数值零判断，含布尔 false；缺失/null/空字符串/字符串零不因此关闭。功能默认值来自原 32 个字段，其中 7 个默认 1，其余默认 0，compatibility 缺失/null 仍关闭。功能值按 Python 整数转换，只有结果为零才静默拒绝，不夹到 1—3 等界面范围；无效类型、格式和非有限数值返回普通错误。
- 为保留整数、浮点截断及大数行为使用标准库 big.Int；文本保留符号、空白、下划线和 Unicode 十进制数字。二进制按 ASCII 读取，BSON JavaScript 仅读取文本、不执行代码。已核实的 Python 运行时十进制文本上限为 4300 位，Go 同步此边界，没有新增运行配置或依赖。
- 同步 main/serve、UID、既有测试和文档。数据库仍由 runApp 统一持有，服务和命令退出后断开。当前只注册 UID 的五个名称；本步未迁移团队报点、总开关写入、功能设置目录或复合消息兼容转换。32 个字段的默认规则不代表其对应业务已可用。

### 已执行验证

1. 提取并执行 Python 原始定义，使用 moemoe 0.0.9、PyMongo 4.17.0 和独立 MongoDB Community 8.0.38 临时实例生成 `testdata/switch_checks.json`。记录四个源文件 SHA-256、运行时版本和整数文本上限；未导入业务初始化、读取运行配置或连接正式数据。生成器与临时文件留在系统临时目录。
2. 新增 166 组样本：112 组档位、28 组开关、26 组完整命令流程。Go 比对实际回复、静默、错误归属、Handler 执行次数、授权原文档、查询条件与次数；验证管理检查先于授权、总开关先于功能，以及购买人复用一次查询。旧 33/31/56 组样本内容和来源不变。
3. 四个并发命令以真实隔离库验证不同群、机器人和购买人各自的授权；同群后续执行重新读取已关闭状态，其他机器人不能复用授权。嵌套调用验证 return、Check false、rejection、finish、cancel、普通错误和 panic 不改写外层或污染下一条命令。没有新增业务 panic 恢复边界。
4. 暂存及最终业务目录均完成完整回归；最终 `go test -json -count=1 -timeout=90s ./...` 为 **374 个测试及子测试通过，零失败、零跳过**。两个模块 `go test`、`go vet` 通过；业务 Windows 构建、`go mod tidy -diff` 通过，gofmt 无待格式化文件。模块文件、依赖、配置示例和铁律未改动。
5. 已尝试本步相关 `-race` 测试，MSVC cl.exe 仍报 D8021（`/Werror`），竞态检测未执行。普通并发测试通过不代表竞态检测通过。Go 遥测目录权限提示未影响成功检查的退出状态；没有重复已知本地替换模块的 missing ziphash 检查。

### 自查与停止位置

按铁律检查迁移范围、职责、命名、Go 格式、原字段/查询/错误语义、context 和生命周期、日志及凭据处理。现有共享检查完成调用调整，未保留旧参数接口或第二份实现；源码只增加本步需要的上下文与开关读取。业务共变更 15 个文件，原文件在同步前校验哈希；无正式配置覆盖、生产读写、自动索引、部署、Git 提交或 Python 源码修改。

验证限于 Windows、本地 robot 和隔离 MongoDB 8.0.38；未验证真实 QQ、正式数据库拓扑或 Linux。下一步为 **S2.4：团队报点（bd/qte/报点）**，本轮完成 S2.3 后停止。

## 31. seasun S2.4：团队报点（2026-11-26）

按用户要求先读两个项目铁律，再核对 Python 团队报点的注册、参数、算法和命令流程。只完成 S2.4；业务在 `D:/萌萌/new/seasun`，框架只更新迁移计划与本交接记录。

### 实际实现

- 新增 `qte.go`，在现有 commandDefinitions 登记“团队报点”，别名 bd/qte/报点，用法“报点 <4个点位>”，分组“配装工具”及原说明。框架权限为 Group，继承全局 to_me；复用 S2.3 的授权、总开关和 content 功能检查，不额外要求业务管理权限。
- `qtePoints` 直接调用 moemoe.ParseArgs，只读取第一个参数。空参数返回 usageError；长度、ASCII 数字范围或去重不符返回原 ActionFailed 提示，沿用已有 finish 映射。合法多余参数忽略。未闭合引号/孤立反斜杠按此前确认的严格错误规则处理，包括额外参数部分，不回退为空白拆分。
- `qteAnalyze` 对四个已校验点位计算 24 种敌方配对，保留九位小数评分及同分取首次出现的规则；不排序友方输入。安全点从正对空位中按相邻敌方数选择，同分保留输入顺序，没有候选时显示“无正对的空位”。使用标准库和函数局部状态，没有额外依赖、全局表、缓存或后台任务。
- 同步登记测试、README 与样本说明。现有应用测试入口允许传入隔离数据库，原 UID 测试继续使用 nil；正式 main/serve 的数据库接线已在 S2.3 完成，本步实际验证它。共变更 8 个业务文件，未修改核心接口、已有配置或数据库结构。

### 已执行验证

1. 从 Python `plugin/content/__init__.py`、content.py、config.py 提取原始定义，连同既有命令、授权和纯文本流程实际执行。使用 moemoe 0.0.9 的 Args、名称匹配、权限和分发，PyMongo 4.17.0 查询自己启动的 MongoDB Community 8.0.38 临时实例。未导入业务启动入口、读取运行配置、连接正式数据库或截图服务。
2. `testdata/qte.json` 保存七个业务文件及 Args 源码的 SHA-256、命令资料和 1,739 组对照：全部 1,680 种有序有效点位、24 组参数边界、35 组完整流程。Go 的穷举回归逐条比较三行文本，覆盖评分并列、输入顺序、安全点并列/环绕及无候选；期望值由实际 Python 计算，不在 Go 测试中复制算法生成。
3. 本地 WebSocket 与隔离 MongoDB 验证主名/三个别名、前缀和昵称、大小写及命令边界、群 @/普通群/私聊、to_me、授权/归属/到期、总开关/content、管理员和超管仍受业务检查、静默及错误记录。真实查询的次数和条件与 Python 对比。实际 serve 入口另验证数据库传递、回复及严格引号/转义提示。
4. 暂存及最终业务目录均完成完整回归。最终 `go test -json -count=1 -timeout=90s ./...`：**438 个测试及子测试通过，零失败、零跳过**；1,680 个有效排列在其中一个穷举测试内逐条验证，不额外计作 1,680 个 Go 子测试。两个模块的测试和 vet、业务 Windows 构建、`go mod tidy -diff` 通过，gofmt 无待格式化文件。既有样本、模块文件和依赖保持不变。
5. 已尝试本步相关 `-race`，MSVC cl.exe 因 D8021（`/Werror`）编译失败，竞态检测未运行。Go 遥测目录权限提示未影响成功检查；未重复本地替换模块的既有 missing ziphash 检查。临时脚本、二进制和测试报告均留在系统临时目录。

### 自查与下一步

按铁律检查了范围、注册和调用、参数语义、同分规则、数据库只读、检查顺序、错误与日志归属、context、格式、来源及文档。计算有明确固定规模，不新增并发层或重复协议能力；沿用已确认的解析器和命令控制结果。同步前校验目标原文件哈希，没有覆盖用户配置、改 Python 源码、生产写入、自动索引、部署或 Git 提交。

本步仅验证 Windows、本地 robot 与隔离 MongoDB 8.0.38；真实 QQ、正式数据库拓扑及 Linux 运行未验证。下一步为 **S2.5：机器人总开关命令**，本轮完成 S2.4 后停止。

## 32. 独立截图服务接口资料确认（2026-11-26）

用户提供线上接口 `https://seasun.nicemoe.cn/screenshot`、访问令牌和源码目录 `D:/萌萌/new/screenshot`。本轮只核对接口前置信息，未提前执行 S5.1；当前迁移下一步仍为 S2.5。

- 已读独立项目 docs/SCREENSHOT_API.md，并对照 app.py、screenshot_service/params.py、storage.py。接口为 POST JSON，使用 Bearer 令牌；必填 html 是已经渲染的完整 HTML。selector、视口、scale、format、quality、base_url、资源 headers、script/script_args、wait_for 和毫秒 timeout 按实际契约接入，不传模板名加业务数据。
- 成功 HTTP/status 200，detail.urls 返回 url/cdn/cos，detail.meta 返回实际 width/height/size/format；失败 detail 为字符串。截图、编码、COS 上传和本地缓存由独立服务完成，seasun 使用返回地址，不重复上传。默认值由服务端配置提供，不能将文档的初始配置当作线上部署值已核验。
- 已用给定令牌发送空 JSON，实际收到 HTTP/status 400 和“html 必须是非空字符串”。没有提交有效 HTML，没有生成截图或上传文件；真实出图、COS、返回图片地址及外部资源尚未验证。网页读取工具无法读取该接口，Windows HTTP 客户端的安全包报错后改用 Python 标准 HTTP 客户端完成探测，没有关闭 TLS 校验或跟随重定向。
- 外部字体、CSS、图片和脚本需要可访问的资源地址及服务端 allowed_origins 配置；base_url 用于解析相对资源，不能读取开发机本地目录。后续迁移具体模板时再核对。

只更新迁移计划和本交接文档；已检查内容和源码引用。令牌不保存到仓库文档、示例或源码，未读取/覆盖运行配置，未修改截图服务或 Go 业务代码，也未启动本地截图引擎。

## 33. seasun S2.5：机器人总开关命令（2026-11-26）

本轮先读两个项目铁律，再核对 Python `plugin/manager.py` 的 robot_switch 与共用命令/授权流程，只迁移 S2.5。业务在 `D:/萌萌/new/seasun`；moemoe 仅更新迁移计划和本交接文档。用户已确认：昵称列表必须至少一项，缺失或空列表明确报启动配置错误。

### 实际实现

- `commandDefinitions(nickname)` 绑定配置中的第一个昵称，登记“机器人开关”（无别名、Group 权限、继承全局 to_me）。保留原用法、分组和说明，新增必要的 Patterns/PatternTimeout 元数据并直接交给 moemoe。正则使用现有 regexp2 捕获组；昵称由标准库按字面转义，表达式显式补上 Python 空白中的 U+001C—U+001F；每次匹配预算为 1 秒，与 robot 消息 timeout 分开。
- `robotSwitch(nickname)` 直接返回绑定昵称的命令处理函数。正则入口读取 act；名称入口调用 ParseArgs 并取首个参数，只接受“启用/停用”，合法多余参数忽略。名称入口的未闭合引号或孤立反斜杠沿用已确认的明确错误规则；正则匹配片段外的尾随文字不拆分，保持 Python 行为。
- 业务 Check 使用现有 checkManager；顺序为管理权限、参数、checkAuth、状态与写入。购买人授权在本次命令内复用，管理员/超管仍需有效且归属正确的群授权。没有自动 Checks，因此 status/content 关闭不会阻止重新启用。UID 与团队报点的原规则保持不变。
- `robotEnabled` 抽取既有状态判定，供读取检查和总开关写入共用，保留缺失/null/数值/布尔/字符串等区别。重复状态只回复原提示；状态变化时在 main 集合按 main＋robot 执行一次 UpdateOne，仅 `$set` status 为 BSON int32 的 0/1，不 upsert、不加索引，不覆盖其他字段。
- 保持原先读后写语义，不增加事务、状态条件更新、锁或重试。读取后文档被删除或改归属时，零匹配的已确认更新仍按 Python 回复成功；并发命令读到同一旧状态时都可回复成功。数据库失败保留操作与底层原因；发送失败不回滚已完成的写入，不重写或重发原结果。
- `loadConfig` 对 nicknames 缺失、null 和空列表报明确错误，不给默认昵称；不额外裁剪、去空串或去重。正式入口、所有相关测试调用、README 与样本说明同步调整。配置示例已有昵称，保持原样；无框架接口、依赖或实际配置改动。

### 已执行验证

1. 从 Python 原始注册、处理函数、共用检查和纯文本回复流程提取 AST，使用实际 moemoe 0.0.9、PyMongo 4.17.0 及自己启动的 MongoDB Community 8.0.38 临时实例执行，未导入业务启动入口或读取 config.yml。`testdata/robot_switch.json` 保存四个业务源文件及 Args 的 SHA-256、命令资料和 73 组完整流程。
2. 对照名称/正则、前缀/昵称、特殊字符/控制空白、参数、群 @/普通群/私聊、to_me、管理权限先于参数、参数先于授权、购买人查询复用、授权归属/到期和不同 status 类型。真实命令监听器记录 find/update 顺序、条件、更新值与 upsert/multi；更新后重新读取全部 BSON 文档，逐项比较原类型和未知字段。额外群/机器人记录验证写入同时限定两个标识，测试集合无唯一索引不改变正式部署约束。
3. Python 与 Go 均验证读取后删除文档/改归属的零匹配结果。Go 另验证两条并发命令都完成读取后再更新，真实 MongoDB 文档校验失败保留 code 121、发送更新前取消保留 context.Canceled、发送失败保留原协议错误且不回滚/重复写入。日志由框架记录一次。
4. 应用入口验证昵称配置、严格引号/转义、停用与重新启用；停用期间独立本地命令连接等待报点执行结束，确认无回复，UID 仍可用，重新启用后报点恢复。所有连接与数据均为本地测试，未发送真实群消息。
5. 暂存目录完整回归通过，补入四个控制空白样本后针对验证通过；同步到最终业务目录再次执行 `go test -json -count=1 -timeout=90s ./...`：**525 个测试及子测试通过，零失败、零跳过**。两个模块的完整测试及 vet 通过；业务 Windows 构建、`go mod tidy -diff` 通过，`gofmt -l .` 无输出。旧样本、模块文件、依赖、配置示例和铁律哈希保持不变。
6. 已尝试总开关并发用例的 `-race`，本机 MSVC cl.exe 报 D8021（`/Werror`）而未运行竞态检测。Go 遥测目录权限提示未影响成功检查；没有重复本地替换模块既有的 missing ziphash 检查。生成器、临时数据库、二进制和报告均在系统临时目录，测试只关闭自己启动的进程。

### 自查与停止位置

按铁律检查本步范围、名称和匹配、权限/检查顺序、BSON 类型与写入条件、错误与取消、日志归属、生命周期、来源、格式和文档。总开关判定只有一份；核心库能力直接复用，没有额外协议、默认值、数据修复、后台任务或截图实现。业务共同步 16 个文件，先核对全部原文件哈希，再逐项核对写入内容；未覆盖实际配置、修改 Python 或截图项目、写正式数据库、部署或 Git 提交。

验证范围为 Windows、本地 robot 和隔离 MongoDB 8.0.38；真实 QQ、正式数据库拓扑与 Linux 运行未验证。下一步为 **S2.6：功能开关及档位设置**，本轮停止于 S2.5。

## 34. seasun S2.6：功能开关及档位设置（2026-11-26）

先读两个项目铁律，核对 Python manager.py 的 feature_switch/set_level、member.py 的 SWITCH_CONFIG/COLUMNS，以及共用检查、参数与错误流程。本轮只执行 S2.6，业务目录仍为 `D:/萌萌/new/seasun`。

### 用户确认的范围

当前已迁移业务中只有“查询功能”（content，控制团队报点）可开放，Python 的该项没有档位。有档位的搭话和推送业务尚未迁移。用户明确选择“迁移并测试档位逻辑，目录只开放查询功能”；因此通用轮换逻辑已实现，但生产目录不含带档位条目。赤兔服务器绑定、主动推送权限查询和休眠模式附加提示等业务特殊分支仍需随对应功能迁移，不能仅添加目录条目便宣称这些业务可用。

### 实际实现

- 新增 `feature_switch.go`，`featureSettings` 由注册函数局部持有，仅包含查询功能。正则候选和两个处理函数绑定同一目录，不使用全局可变配置或另一个协议层。目录项仅保存名称、字段与实际需要的档位名称；既有 32 个字段的缺失/null 默认值和转换继续复用 switchLevel，没有复制一份默认值表。
- 在 commandDefinitions 登记“开关”（用法“开启<功能名> / 关闭<功能名>”）和“设置”（用法“设置 <功能名>”），无别名、Group 权限、继承全局 to_me，保留原分组和说明。正则直接交给 moemoe，统一复用 Python 空白表达式和现有 1 秒预算；原机器人总开关的表达式行为未改变。
- 两项命令顺序为 Check 管理权限 → Checks 授权/总开关 → 参数 → 功能状态/档位 → 写入。购买人查询复用、管理员/超管仍需授权的规则不变；总开关关闭时静默，不进入参数解析或写入。没有额外要求查询功能本身已开启，关闭后可正常重新开启。
- 名称入口显式 ParseArgs，开关取动作和功能名、设置只取功能名，合法多余参数忽略。少参、错误动作及未开放名称返回原用法提示；正则只读取捕获组，未匹配的尾随文字不解析。严格引号/转义错误继续沿用用户此前确认的 Go 行为。
- 开关把 switchLevel 的非零值视为开启，重复状态只回复原提示。状态变化仅按 main＋robot 将目标字段写为 BSON int32 的 0/1，不恢复旧档位、不 upsert。通用设置先检查是否有档位，再读当前值；0 提示先开启，低于最高档时加一，否则回到 1，写入后返回对应档位名称。“设置查询功能”实际返回“该功能没有档位可设”。
- 保留原先读后写与错误边界，不加事务、锁、条件更新或重试。负档位可能先更新成功，再因无档位名称返回普通错误；不夹取或修复旧值。写入按数值范围保留 BSON int32/int64，超过 int64 在发送更新前失败。读取后文档被删除/改归属的零匹配、并发命令读同值后写同值、发送失败不回滚均保留。
- 两个开关样本实际共用回执/数据库操作验证，原 S2.5 对照流程提取到 `switch_command_test.go`，相关测试调用同步更新；没有保留两份相同验证流程。配置、依赖、框架导出接口、已有业务实现和旧样本不变，README 与样本说明同步。

### 已执行验证

1. 提取未改写的 Python 原始 AST，实际运行 moemoe 0.0.9、PyMongo 4.17.0 和自己启动的 MongoDB Community 8.0.38 临时实例。按用户确认的目录范围传入 member 配置，不导入业务启动入口、不读取 config.yml、不连接正式数据库或服务。`feature_switch.json` 保存五个业务文件与 Args 的 SHA-256、实际命令资料、原设置资料和 229 组流程。
2. 190 组当前目录流程覆盖名称/正则、昵称/前缀、Unicode/控制空白、参数、权限/授权/总开关顺序、购买人查询复用、管理员/超管、群 @/普通群/私聊、to_me、默认值/BSON 转换、重复状态、无档位以及所有未迁移功能的名称开关、裸正则和名称设置拒绝。39 组仅在测试中绑定原档位资料，验证两档/三档及各名称、缺失/null/0、数值/文本、超最高档、负数、int32/int64 与编码溢出。赤兔样本始终提供已绑定服务器，只验证通用两档轮换，未声称其业务约束已迁移。
3. 命令监听器记录真实 find/update 的顺序、条件、更新值、upsert/multi；操作后重新读取全部原始 BSON，比较字段与类型。额外群和机器人记录验证复合写入范围；读取后删除/改归属验证零匹配结果。测试集合未建立唯一索引，不改变正式部署约束。
4. 本地 robot 与隔离数据库额外验证 MongoDB 校验失败保留 code 121、更新发送前取消保留 context.Canceled、发送失败保留协议错误且不回滚或重复轮换、错误只记录一次，以及两个命令同时读取旧档位后的真实写入结果。实际应用验证严格参数错误、关闭查询后报点静默、UID 仍可用、设置查询无档位、重新开启后恢复报点，总开关关闭先于参数错误且阻止功能设置。
5. 暂存目录的新增及受影响定向回归 **318 个测试及子测试通过**。同步到最终目录后，`go test -json -count=1 -timeout=90s ./...`：**768 个测试及子测试通过，零失败、零跳过**。两个模块完整测试和 vet 通过；业务 `go build` 普通 Windows 编译成功，产物在系统临时目录 `seasun-s2-6.exe`；`go mod tidy -diff` 和 `gofmt -l .` 检查通过。
6. 本步没有重复运行已知不支持的 `-race`；上一轮已实际确认 MSVC cl.exe 的 `/Werror` D8021 错误。竞态检测未执行不影响本步普通 Go 编译成功，普通并发用例通过也不等于竞态检测通过。Go 遥测目录权限提示不影响成功命令；未重复本地替换模块既有 missing ziphash 检查。临时生成器、报告和二进制留在系统临时目录。

### 铁律自查与停止位置

逐项检查目录范围、参数和匹配、命令权限/检查顺序、状态/档位含义、BSON 类型与写入过滤、失败/取消/回复顺序、局部状态归属、依赖复用、源码来源、格式及文档。实际目录仅查询功能，通用档位按已确认范围实现和验证；没有提前接入推送/服务器绑定/截图，也没有新的后台任务或资源生命周期。

共同步 9 个业务源码、测试、样本和文档文件；同步前核对全部原文件哈希，再核对写入内容，另 30 个原文件保持不变。未覆盖实际配置、修改 Python/截图项目、操作正式数据库、部署或 Git 提交。验证仅覆盖 Windows、本地 robot 与隔离 MongoDB 8.0.38；真实 QQ、正式数据库拓扑、Linux 与竞态检测未验证。下一步为 **S2.7：服务器名称映射、群服务器读取与绑定区服**，本轮到此停止。

## 35. seasun S2.7 服务器名称映射、群服务器读取与绑定区服（2026-11-26）

业务实现位于 `D:/萌萌/new/seasun`。群管理者、超级用户或授权购买人在有效授权且总开关开启的群里发送 `/绑定区服 双梦`，会将本群默认服务器设为“梦江南”。命令继承群聊权限和全局 `to_me`。原有五个命令别名、16 个服务器主名和 30 个服务器别名均已接入。详见[用法和服务器表](../new/seasun/README.md#群服务器与绑定区服)。

群服务器读取直接复用本次授权文档。没有缓存才按 `main` 查询并投影 `server`，返回原始 BSON 字段。只读投影不会成为授权缓存。绑定按 `main` 和 `robot` 执行一次 `$set`，只写主名。MongoDB 确认有修改时回复成功，修改数为零时回复“本群已绑定该服务器，无需重复绑定”。如果检查后记录被删除或改归属，同样沿用这条原提示。未确认写入时修改数不可用，Python 的 `modified_count` 会抛出 `InvalidOperation`，Go 走普通错误流程。

验证使用 Python moemoe 0.0.9、PyMongo 4.17.0、本机 MongoDB 8.0.38 临时实例和本地 robot。193 组样本包含 58 组映射、34 组读取及 101 组命令流程。逐项对照回复、查询条件和投影、更新及最终 BSON。另验证并发绑定同一新服务器得到一次成功和一次重复提示、更新前取消、MongoDB 校验错误 121，以及回复失败时保留已完成的写入。严格引号和转义提示通过实际应用入口验证。详见[样本来源与说明](../new/seasun/testdata/README.md#serverjson)。

定向回归通过 511 个测试及子测试。在最终业务目录执行 `go test -json -count=1 -timeout=90s ./...`，**972 个测试及子测试通过，零失败、零跳过**。moemoe 完整回归、两个模块的 `go vet ./...`、业务 `go mod tidy -diff` 和 `gofmt -l .` 均通过。`go build` 生成 Windows amd64 程序 `%TEMP%\seasun-s2-7.exe`，已执行 `-h` 验证命令行入口。

按两个项目铁律核对了权限和参数顺序、读写范围、BSON 类型、取消和错误归属、来源、格式及文档。十个交付文件与暂存文件逐一核对，新命令与已有开关共用 `command_write_test.go`。本地验证覆盖 Windows 和隔离的单机 MongoDB。真实 QQ 和生产数据库未联调。本机 Go 使用 MSVC，本次未运行 `-race`，已知工具链限制见第 33 节。迁移停在 S2.7。

## 36. seasun S3.1 共用业务 HTTP 客户端（2026-11-26）

各命令通过应用共享的客户端向业务站点发起 POST。应用创建一次客户端，命令退出后释放空闲连接。现有六条命令仍可沿用原配置，查询时才需要 `routes.seasun` 和 `routes.token`。完整读取响应后检查 HTTP 状态，2xx 返回整份 UTF-8 JSON，业务 `status/detail` 留给调用方处理。详见[业务 HTTP 请求](../new/seasun/README.md#业务-http-请求)。

对照 Python `Driver.post`，只有 TCP 拨号或 TLS 握手的非超时故障才重新发送请求。最多额外尝试三次，每次等一秒。等待连接池、建连及每次读写分别计时 120 秒。请求和等待均响应取消。站点 HTTP 状态、代理拒绝、JSON 解析及发送后的读写故障直接返回。命令仍通过已有异常边界记录最终失败，并向用户发送通用提示。

28 组请求与响应、12 组重试样本来自以 HTTPX 模拟传输执行的原始 Python 方法。本机另外验证了 TCP 拒绝、TLS 握手中断后成功、握手超时、代理 407、传输中断、连接复用、并发等待和命令错误提示。凭据和查询串使用占位值。见[样本来源和测试](../new/seasun/testdata/README.md#query_httpjson)。

最终业务目录的 `go test -json -count=1 -timeout=90s ./...` 通过 **1,038 个测试及子测试，零失败、零跳过**，数据库回归使用本机隔离的 MongoDB 8.0.38。moemoe 全量测试、两个模块的 `go vet ./...`、业务 `gofmt -l .` 与 `go mod tidy -diff` 均通过。已编译 Windows amd64 程序 `%TEMP%\seasun-s3-1.exe` 并运行 `-h`。尝试运行定向 `-race` 时，本机 MSVC 在编译 runtime/cgo 时报 D8021（`/Werror`），竞态检测未执行。真实业务站点与 QQ 未联调。下一步为 S3.2。

## 37. seasun S3.2 高级查询凭证、直接查询与 action 请求（2026-11-26）

业务实现位于 `D:/萌萌/new/seasun`。直接查询在 `token` 集合先匹配 `status: 1`，再由 MongoDB 随机抽取一条记录。将选中记录的 `token`、`node` 写入请求正文的 `ticket`、`node`，覆盖调用方的同名参数。一次查询的建连重试沿用同一份正文，下一次独立调用重新抽取。无可用记录时返回业务状态 503，并向用户回复“没有可用的高级查询凭证”。缺字段或凭证无法编码成 JSON 时，流程在发送前返回错误。

action 通过独立的 JSON 和表单入口发送，均使用站点 `token` 请求头。表单沿用 `url.Values` 表达重复字段和空值。每个入口都返回完整响应，调用方可以区分上游业务状态、HTTP 状态和本地无凭证。见[实现与调用说明](../new/seasun/README.md#高级查询凭证与-action-请求)。

38 组 Python 对照来自原始 `Driver.ticket/connect/call/post`，使用 PyMongo 4.17.0、隔离 MongoDB 8.0.38 以及 HTTPX 0.28.1 的模拟传输。Go 回归逐项核对 MongoDB 聚合、实际 HTTP 请求、返回值和错误。另以本地请求验证重试期间改写凭证、并发时成对选择、准备请求的错误顺序、取消和 MongoDB 断开，用模拟 robot 验证缺凭证及上游 503 的回复和日志。见[样本与测试](../new/seasun/testdata/README.md#query_actionsjson)。

定向回归通过 111 个测试及子测试。最终业务目录运行 `go test -json -count=1 -timeout=90s ./...`，**1,083 个测试及子测试通过，零失败、零跳过**。moemoe 全量测试、两个模块的 `go vet ./...`、业务 `gofmt -l .` 和 `go mod tidy -diff` 均通过。已编译 Windows amd64 程序 `%TEMP%\seasun-s3-2.exe` 并运行 `-h`。本机 MSVC 编译 runtime/cgo 时报 D8021（`/Werror`），定向 `-race` 未能运行。真实业务站点与 QQ 未联调。下一步为 S3.3。

## 38. seasun S3.3 今天日常（2026-11-26）

业务入口在 `D:/萌萌/new/seasun`。群成员可用“今天日常”“日常”“周常”查询同一份日历。命令继承全局 `to_me`，先检查授权、总开关和查询功能，再通过共享客户端向 `/active/calendar` 提交 `num: 0` 与选中的 `ticket`、`node`。回复取上游日期与星期，按 Python 原顺序发送一条纯文本。周三、周五的空首领列表省略该行，缺少 `leader` 字段会触发通用异常提示。[命令说明](../new/seasun/README.md#今天日常)

执行 Python 原实现生成 49 组响应和 25 组命令流程。Go 使用本地 robot、HTTP 服务及隔离 MongoDB 8.0.38，核对完整文字、业务失败和静默、授权及开关、查询参数和错误记录次数。应用入口另验证了主名和两个别名，以及停机时取消正在等待的查询。[对照样本与测试](../new/seasun/testdata/README.md#dailyjson)

定向回归通过 80 个测试及子测试。最终目录的全量回归通过 **seasun 1,160 个、moemoe 437 个测试及子测试，均零失败、零跳过**。两个模块的 `go vet ./...` 通过，业务目录的 `gofmt -l .` 和 `go mod tidy -diff` 均无差异。Windows amd64 程序 `%TEMP%\seasun-s3-3.exe` 已编译并运行 `-h`。定向 `-race` 因本机 MSVC 拒绝 runtime/cgo 的 `/Werror` 参数（D8021）未能运行。真实 QQ 与业务站点尚未联调。下一步为 S3.4。

## 39. seasun R1 启动配置与 MongoDB 连接（2026-11-26）

配置类型及读取入口位于 `src/common/config.go`。MongoDB 连接、认证检查及关闭位于同包的 `database.go`。应用入口直接调用 `common.LoadConfig`、`common.ConnectDatabase` 和 `common.DisconnectDatabase`。站点凭证仍在发查询时检查。配置、URI 合并和连接错误的单元测试随实现迁移，使用隔离 MongoDB 的认证和应用停机测试由根包调用公共入口。[配置实现](../new/seasun/src/common/config.go) · [连接实现](../new/seasun/src/common/database.go) · [应用集成测试](../new/seasun/database_integration_test.go)

拆分前后各运行一遍业务全量回归，1,160 个测试及子测试逐名一致，零失败、零跳过。拆分后根包通过 1,139 项，公共包通过 21 项。moemoe 全量通过 437 项，两个模块的 `go vet ./...` 通过，业务 `gofmt -l .` 和 `go mod tidy -diff` 均无差异。

从业务项目根目录编译并更新了 `seasun.exe`。交付文件已验证 `-h`、配置文件缺失、使用示例 JSON 格式在独立认证库登录并连接业务库、机器人接入路径的 403 和未知路径的 404。发送 Ctrl+Break 后进程返回 0，监听端口已释放。验证使用临时 MongoDB 8.0.38 和本机 HTTP。定向 `-race` 因本机 MSVC 拒绝 runtime/cgo 的 `/Werror` 参数未能运行。下一步为 R2。[交付程序](../new/seasun/seasun.exe)

## 40. seasun R2 业务 HTTP 与凭证查询（2026-11-26）

`src/common/query` 统一保存 HTTP 传输、ticket/node 抽取和 JSON/表单 action 请求。应用通过 `query.New` 创建共享客户端，命令退出后调用 `Client.Close` 释放空闲 HTTP 连接，数据库仍由应用关闭。现有业务直接调用 `Post`、`Connect`、`Call` 和 `CallForm`。HTTP 状态错误可通过 `query.StatusError` 取得操作和状态码。[HTTP 实现](../new/seasun/src/common/query/http.go) · [凭证与 action](../new/seasun/src/common/query/query.go)

查询缺凭证和命令正常结束共用 `common.Finish`，保留 Message 的 nil/空字符串区别和 Status 的 JSON 类型。所有调用已更新，原根目录的查询实现已移除。没有改变请求、重试、权限、回复、配置及依赖约定。根目录 Go 文件由 30 个减至 26 个，其中实现 11 个、测试 15 个；其余命令按后续 R 步骤分别迁移。[共享业务结果](../new/seasun/src/common/result.go)

HTTP、传输和凭证测试随实现迁移，78 组专用对照样本逐字节保持不变。完整机器人查询命令测试留在根目录 `query_integration_test.go`，日历测试继续通过应用入口验证。跨包共用的隔离 MongoDB、数据断言和日志捕获集中在 `internal/testutil`，生产程序不依赖这个测试包。[查询测试与样本说明](../new/seasun/testdata/README.md#query_actionsjson)

定向回归通过 220 项。拆分前后分别执行全量业务回归，**1,160 个测试及子测试逐名一致，零失败、零跳过**。拆分后根包 1,030 项、公共包 21 项、查询包 109 项；moemoe 全量通过 437 项。两个模块的 `go vet ./...` 通过，业务 `gofmt -l .` 和 `go mod tidy -diff` 均无差异。

已从项目根目录编译并更新 Windows amd64 `seasun.exe`，对交付程序验证了 `-h`、配置缺失、示例 JSON 格式、隔离 MongoDB 认证、HTTP 403/404，以及 Ctrl+Break 返回 0 并释放端口。定向 `-race` 仍因本机 MSVC 拒绝 runtime/cgo 的 `/Werror` 参数而未能运行。验证只使用本机服务与临时数据库，真实 QQ、业务上游及生产部署尚未联调。下一步为 R3.1。[交付程序](../new/seasun/seasun.exe)

## 41. seasun R3.1 命令上下文、授权与开关检查（2026-11-26）

`src/common/command` 提供 `Context`、`Checks`、`Rejection` 以及 `CheckAuth`、`CheckManager`、`CheckSwitch`、`RobotEnabled`、`SwitchLevel`。每次命令仍由执行入口创建独立上下文，应用注入数据库、查询客户端和超级用户配置；购买人的原 BSON 授权仅供本次命令复用。各业务直接使用新包，根目录的登记类型改名为 `commandDefinition`，避免与包名冲突。命令执行、回复及错误处理保留在根目录，按 R3.2 单独迁移。[上下文与拒绝结果](../new/seasun/src/common/command/context.go) · [授权检查](../new/seasun/src/common/command/auth.go) · [开关读取](../new/seasun/src/common/command/switch.go)

重新核对 Python `Checks.auth/manager/switch`、`checks` 与 `switch_level`。本步保留超级用户和群管理者的短路、购买人单次查询复用、授权归属及到期规则、总开关先于功能检查、静默拒绝和所有 BSON 空值/档位转换语义；没有改变命令、配置、依赖、数据库写入或消息顺序。原根目录的授权和开关读取实现已移除，根目录 Go 文件由 26 个减至 23 个，其中实现 9 个、测试 14 个。

授权专用测试和 56 组样本随实现迁移；档位与开关测试在命令包中读取根 `testdata/switch_checks.json`，与根目录的完整命令流程共用同一份样本及读取函数。56 组授权和 166 组开关/流程样本逐字节保持不变。机器人检查与回复流程集中在 `checks_integration_test.go`，上下文并发、跨群/机器人、嵌套及各种退出路径仍通过根目录的实际命令执行入口验证。[样本与测试说明](../new/seasun/testdata/README.md#auth_checksjson) · [上下文隔离（现位置）](../new/seasun/src/common/command/command_test.go)

定向回归通过 277 项。拆分前后全量业务回归的 **1,160 个测试及子测试逐名一致，零失败、零跳过**。拆分后根包 829 项、公共包 21 项、命令包 201 项、查询包 109 项；moemoe 全量通过 437 项。两个模块的 `go vet ./...`、业务 `gofmt -l .` 和 `go mod tidy -diff` 通过，生产依赖中不含 `internal/testutil`。

已编译并更新项目根目录的 Windows `seasun.exe`。交付程序验证了 `-h`、配置缺失、示例 JSON 格式、隔离 MongoDB 认证、HTTP 403/404，以及 Ctrl+Break 正常返回 0 并释放端口。定向 `-race` 因本机 MSVC 的 runtime/cgo `/Werror` 编译错误（D8021）未能运行。全部验证使用本机模拟服务及隔离 MongoDB，真实 QQ、业务上游及生产部署尚未联调。下一步为 R3.2。[交付程序](../new/seasun/seasun.exe)

## 42. seasun R3.2 命令执行、回复与错误处理（2026-11-26）

业务命令资料统一为 `command.Definition`，执行入口为 `Definition.Execute`，用法错误为 `command.UsageError`。执行器、文字发送和错误提示位于 `src/common/command`，每条命令仍独立创建上下文，按原顺序完成检查、处理与回复。应用入口调用根目录 `commands.go` 的 `registerCommands`，将同一份七项命令资料按原顺序注册到 moemoe，匹配及框架权限仍交给 moemoe。[执行器](../new/seasun/src/common/command/command.go) · [错误提示](../new/seasun/src/common/command/report.go) · [注册汇总](../new/seasun/commands.go)

日历和错误提示共用的 JSON 空值判断迁入 `common.EmptyJSONValue`，没有保留重复实现。重新对照 Python 的 `on_command`、`tip`、控制结果及 `report`；保留静默、nil/空字符串、错误码优先级与类型、取消、独立发送期限和提示失败时的原错误。Go 已确认的严格参数错误与单次日志归属保持不变。原根目录 `command.go`、`report.go` 已移除，根目录 Go 文件由 23 个减至 21 个，其中实现 8 个、测试 13 个。[共享 JSON 语义](../new/seasun/src/common/json.go)

直接验证执行器的上下文并发、嵌套、退出和取消测试迁入包内。使用本地 robot 的 31 组命令流程、UID 及错误提示集成测试继续留在根目录，分别位于 `commands_test.go`、`identity_test.go` 和 `report_integration_test.go`；应用入口继续验证注册、权限、发送和停机。七项命令资料及顺序、注册循环、用法格式化和发送期限与迁移前核对一致，全部对照样本逐字节保持不变。[执行器测试](../new/seasun/src/common/command/command_test.go) · [命令流程](../new/seasun/commands_test.go) · [失败与超时提示](../new/seasun/report_integration_test.go)

定向回归通过 217 项。拆分前后全量业务回归的 **1,160 个测试及子测试逐名一致，零失败、零跳过**。拆分后根包 819 项、公共包 21 项、命令包 211 项、查询包 109 项；moemoe 全量通过 437 项。两个模块的 `go vet ./...`、业务 `gofmt -l .` 和 `go mod tidy -diff` 通过，生产依赖中不含测试工具包。

项目根目录的 Windows `seasun.exe` 已重新编译并更新。交付程序验证了 `-h`、配置缺失、示例 JSON 格式、隔离 MongoDB 认证、HTTP 403/404，以及 Ctrl+Break 返回 0 并释放端口。定向 `-race` 仍因本机 MSVC 拒绝 runtime/cgo 的 `/Werror` 参数（D8021）而未能运行。没有连接真实 QQ 或业务上游，也未部署生产服务。下一步为 R4。[交付程序](../new/seasun/seasun.exe)

## 43. seasun R4 按业务功能分组并迁移今天日常（2026-11-26）

用户明确功能目录应按查询、娱乐等业务用途分组。本轮将该规则写入 seasun 铁律和目录计划：查询功能归 `src/app/query`，娱乐功能后续归 `src/app/entertainment`；模块内按具体命令分文件。今天日常与后续的团队报点归同一查询模块，授权及群设置仍各自归组，未迁移模块不预建空目录。共用 HTTP 客户端继续位于 `src/common/query`，原菜单分组与功能开关字段不变。

今天日常的定义、两个别名、处理函数和日历文本转换已迁入 `src/app/query/daily.go`。`query.TodayDaily()` 返回完整命令定义，根目录 `commands.go` 按原有七项命令顺序注册。重新核对 Python 命令入口和 `content.daily(0)`；请求仍为 `/active/calendar`、`num: 0`，正文、检查、状态、空值和错误语义保持原样。原根目录 `daily.go` 已移除，根目录 Go 文件由 21 个减至 20 个，其中实现 7 个、测试 13 个。[查询命令](../new/seasun/src/app/query/daily.go) · [注册汇总](../new/seasun/commands.go)

49 组响应对照随实现迁入查询模块，25 组命令流程及应用入口、停机取消测试保留在根目录 `daily_integration_test.go`。两处通过 `internal/testutil/daily.go` 读取同一份根目录日历样本，全部样本逐字节保持不变，生产依赖不包含测试工具包。核对确认原处理函数正文和测试断言没有改动。[响应测试](../new/seasun/src/app/query/daily_test.go) · [命令与应用测试](../new/seasun/daily_integration_test.go) · [样本说明](../new/seasun/testdata/README.md#dailyjson)

定向回归通过 77 项。拆分前后全量业务回归的 **1,160 个测试及子测试逐名一致，零失败、零跳过**；拆分后根包 769 项、业务查询包 50 项、公共包 21 项、命令包 211 项、HTTP 查询包 109 项。moemoe 全量通过 437 项。两个模块的 `go vet ./...`、业务 `gofmt -l .` 和 `go mod tidy -diff` 均通过。

已从业务项目根目录编译并更新 Windows `seasun.exe`，对交付程序验证了 `-h`、配置缺失、示例 JSON 格式、隔离 MongoDB 认证、HTTP 403/404，以及 Ctrl+Break 返回 0 并释放端口。定向 `-race` 被本机 MSVC 的 runtime/cgo `/Werror` 编译错误（D8021）阻断，未执行竞态检测。验证限于本机模拟服务与临时数据库，没有连接真实 QQ 或业务上游、覆盖实际配置或部署生产服务。按铁律核对本步范围、包职责、命名、调用、错误与数据语义、测试和文档后交付；下一步为 **S3.4**，本轮到此停止。[交付程序](../new/seasun/seasun.exe)

## 44. seasun S3.4 明天日常、后天日常及别名（2026-11-26）

阅读两项目铁律，核对 Python `plugin/content/__init__.py` 的 `tomorrow`、`after_tomorrow` 与 `content.daily`。查询模块新增 `TomorrowDaily()`、`AfterTomorrowDaily()`：主名“明天日常”“后天日常”，别名“明日日常”“后日日常”，日期偏移分别为 1、2。原 `TodayDaily()` 保留，三条命令绑定各自偏移并复用同一个请求处理函数，日历文本转换保持原样。根目录追加两条注册，现有七条命令的相对顺序不变，合计九条。[查询命令](../new/seasun/src/app/query/daily.go) · [注册汇总](../new/seasun/commands.go)

三条日常均为群权限，继承全局 `to_me`，按群授权、总开关和查询功能检查后抽取凭证。名称后的额外参数继续忽略，日期、星期及“当前时间”标题取原业务结果，不自行计算日期。业务拒绝、空字符串回复、null 静默、HTTP/JSON 故障、取消与日志归属复用现有流程；没有新增配置、数据库写入、模板或截图功能。

新增 `daily_future.json`，由 Python 原始命令、检查、请求与回复定义在 moemoe 0.0.9、HTTPX 模拟传输和隔离 MongoDB 8.0.38 中实际执行生成。两条命令各有 4 组响应、16 组流程，来源与版本记录在样本中；单个别名仅在元数据中统一存为数组。Go 三条日常共用同一个命令对照函数，原有 49 组响应与 25 组今天流程逐字节保持不变。应用入口测试扩展为 `TestApplicationDaily`，验证全部七个日常名称的 HTTP 正文、按不同偏移返回的逐字回复及后天日常的停机取消。[新增样本说明](../new/seasun/testdata/README.md#daily_futurejson) · [集成测试](../new/seasun/daily_integration_test.go)

定向回归通过 113 项。最终业务目录 `go test -count=1 -json -timeout=90s ./...` 通过 **1,195 个测试及子测试，零失败、零跳过**；moemoe 全量通过 437 项。两个模块的 `go vet ./...`、业务 `gofmt -l .` 与 `go mod tidy -diff` 均通过，生产依赖不含测试工具包。按铁律复核本步范围、命名、复用、context、权限、错误和数据语义、调用与文档。

项目根目录的 Windows `seasun.exe` 已更新，验证了 `-h`、配置缺失、现有 JSON 配置格式、隔离 MongoDB 认证、HTTP 403/404，以及 Ctrl+Break 返回 0 并释放端口。定向 `-race` 因本机 MSVC 拒绝 runtime/cgo 的 `/Werror` 参数（D8021）未能运行。未连接真实 QQ 或业务上游，未覆盖实际配置、修改 Python 或核心库代码、部署或提交。下一步为 **R5：团队报点迁入查询模块**，本轮完成 S3.4 后停止。[交付程序](../new/seasun/seasun.exe)

## 45. seasun R5 团队报点及连线算法迁入查询模块（2026-11-26）

阅读两项目铁律，重新核对 Python 团队报点的注册、`content.qte_points` 和 `config.qte_analyze`。命令定义、参数处理、连线与安全点算法已归入 `src/app/query/qte.go`，由 `query.QTEPoints()` 返回完整定义，根目录仍在原位置注册。原 `qte.go` 已移除，没有留下转调入口或重复实现；九项命令及相对顺序不变。[命令与算法](../new/seasun/src/app/query/qte.go) · [注册汇总](../new/seasun/commands.go)

处理函数和算法正文与迁移前逐段一致，保留四个名称、Group 权限、群授权、总开关与 content 检查、原参数和严格引号错误规则。连线仍保持输入顺序、九位小数评分及同分时先出现的排列，安全点仍保持原环绕和并列顺序。没有新增配置、依赖、数据库写入、HTTP 或截图调用。

全部 1,680 种有效排列与 24 组参数边界的测试随实现迁入查询模块；注册、35 组机器人流程和实际应用入口测试保留在根目录 `qte_integration_test.go`。两处共用 `internal/testutil/qte.go` 读取根 `testdata/qte.json`。所有对照样本逐字节保持不变，测试断言除读取位置外未改，样本记录的七个 Python 文件哈希仍与当前来源一致。根目录 Go 文件由 20 个减至 19 个，其中实现 6 个、测试 13 个。[包内测试](../new/seasun/src/app/query/qte_test.go) · [注册与应用测试](../new/seasun/qte_integration_test.go) · [样本说明](../new/seasun/testdata/README.md#qtejson)

定向回归通过 66 项，含所有点位对照及总开关、功能开关与报点的联动。迁移前后全量业务回归的 **1,195 个测试及子测试逐名一致，零失败、零跳过**；迁移后根包 778 项、业务查询包 76 项、公共包 21 项、命令包 211 项、HTTP 查询包 109 项。moemoe 全量通过 437 项。两个模块的 `go vet ./...`、业务 `gofmt -l .` 和 `go mod tidy -diff` 均通过，生产依赖不包含测试工具包。按铁律复核本步范围、职责、命名、错误、数据和协议语义、调用、测试与文档。

项目根目录的 Windows `seasun.exe` 已编译更新，通过 `-h`、配置缺失、现有 JSON 格式、隔离 MongoDB 认证、HTTP 403/404、Ctrl+Break 返回 0 和端口释放验证。定向 `-race` 仍受本机 MSVC 的 runtime/cgo `/Werror` 错误（D8021）阻断。未联调真实 QQ、业务上游或生产数据库，未覆盖实际配置、修改 Python 或核心库代码、部署或提交。下一步为 **R6：UID 及其别名迁入授权模块**，本轮完成 R5 后停止。[交付程序](../new/seasun/seasun.exe)

## 46. seasun R6、R7.1、R7.2、R7.3 完成剩余目录拆分（2026-11-26）

用户明确要求“剩下的一起搬”，本轮按该授权合并完成四个剩余目录步骤；业务进度仍为 S3.4，没有提前实现 S3.5。开工重读两项目铁律，核对 Go 当前实现、既有样本和 Python UID、总开关、功能开关、档位、服务器映射及绑定流程。

UID 定义、别名和处理迁入 `src/app/auth/identity.go`，由 `auth.UID()` 返回定义。总开关、功能开关与档位、服务器映射与群绑定分别迁入 `src/app/group/robot_switch.go`、`feature_switch.go`、`server.go`，由 `group.RobotSwitch(nickname)`、`group.FeatureSwitches()`、`group.BindServer()` 提供定义。功能名称匹配和两个处理函数共用同一份仅开放查询功能的目录。根目录只按原九项顺序汇总和注册，已移除旧实现，没有保留转调入口。[注册汇总](../new/seasun/commands.go) · [UID](../new/seasun/src/app/auth/identity.go) · [群设置](../new/seasun/src/app/group/server.go)

8 个原处理函数、名称映射及群服务器读取函数逐段核对内容一致，保留参数、昵称正则、管理与授权检查顺序、原始 BSON、写入过滤条件、修改数、取消和错误语义。服务器映射、群读取和业务处理仍为包内函数，没有为测试公开额外生产接口。未新增配置、依赖、可用功能或数据库规则。

UID 的 33 组对照和群设置的 73＋229＋193 组对照随实现迁入对应模块，写入、取消、回复失败和并发测试保留。实际应用的跨命令联动合并至根目录 `group_integration_test.go`，直接检查绑定最终持久化结果；群读取本身的 34 组对照和 BSON/错误测试保留在包内。原本地 robot 工具迁入共用的 `internal/testrobot`，样本和数据库工具继续归 `internal/testutil`，避免复制测试实现或引入低层测试的依赖环。12 份对照样本逐字节不变，74 个测试入口全部保留。根目录 Go 文件由 19 个减为 **11 个：2 个业务实现、9 个集成测试文件**。[UID 对照](../new/seasun/src/app/auth/identity_test.go) · [群命令写入对照](../new/seasun/src/app/group/command_write_test.go) · [应用联动](../new/seasun/group_integration_test.go)

定向回归通过 572 项。迁移前后全量业务回归的 **1,195 个测试及子测试逐名一致，零失败、零跳过**；最终根包 219 项、授权模块 34 项、群设置模块 525 项、业务查询模块 76 项、公共包 21 项、命令包 211 项、HTTP 查询包 109 项。moemoe 全量通过 437 项。两模块 `go vet ./...`、业务 `gofmt -l .` 和 `go mod tidy -diff` 通过，生产依赖中不含两个测试工具包。

从实际业务目录编译并更新根目录 Windows/amd64 `seasun.exe`，交付程序通过 `-h`、缺失配置、现有 JSON 配置格式、隔离 MongoDB 认证、HTTP 403/404，以及 Ctrl+Break 返回 0 和端口释放验证。定向并发 `-race` 在编译 runtime/cgo 时被本机 MSVC 的 `/Werror` 错误（D8021）阻断，未执行竞态检测。此次仍只验证本地模拟服务与隔离数据库，未联调真实 QQ 或业务上游，未改实际配置、Python 或核心库代码，未部署、提交。已同步 README、样本说明、迁移计划、旧示例引用和交接记录，按铁律检查职责、命名、调用、错误、协议与数据语义后交付。下一步为 **S3.5**，恢复按业务小步迁移。[交付程序](../new/seasun/seasun.exe)

## 47. seasun S3.5 可选参数与角色绑定（2026-11-26）

**本步已完成并停止。** 用户要求“写完停下来，然后写交接文档”；本节是本轮交接，不授权继续 S3.6。开工已读两项目铁律，按实际 Python 定义、原命令流程和 BSON 资料迁移，没有改框架接口、业务配置或加入新依赖。

实际代码在 `D:/萌萌/new/seasun`，不是 moemoe 核心库。该目录仍是独立 Go 模块，通过 `replace moemoe => ../../GoBot` 引用库；当前不在 Git 仓库中，本轮未初始化或提交。根目录为 12 个 Go 文件，其中 2 个生产文件、10 个集成测试文件。框架生产代码和 Python 源码未修改，真实 `config.json` 未读取或覆盖。

| 位置 | 已完成内容 |
|---|---|
| [可选参数](../new/seasun/src/common/params/params.go) | `Sole`、`Text`、`Role` 接收当前 context、命令上下文和框架 Args；分别实现可选服务器、自由文本和最近绑定角色选择 |
| [服务器映射与群读取](../new/seasun/src/common/params/server.go) | 原 16 个主名、30 个别名与群绑定读取迁入实际共用包；`params.Server` 供绑定区服直接调用，没有第二份映射 |
| [角色命令](../new/seasun/src/app/group/role.go) | `group.BindRole()`、`group.ViewRoles()` 提供定义、处理与角色资料/日期展示 |
| [业务 JSON](../new/seasun/src/common/query/query.go) | `query.BSONValue` 与原凭证转换复用同一实现，在实际请求编码时保留原类型或报错 |
| [注册汇总](../new/seasun/commands.go) | 原九项顺序不变，末尾加入绑定角色和查看角色，合计十一项 |

`绑定角色` 别名为 `角色绑定`；`查看角色` 别名为 `角色查看`、`我的角色`。两条命令属于“角色绑定”分组，仅群聊并继承全局 `to_me`，依次检查授权、总开关、查询功能 `content`，不要求管理权限。绑定必须给出角色参数，复用框架严格引号解析；查看完全忽略多余参数，包括格式不完整的引号。

可选服务器先匹配已知主名/别名，否则读取群绑定；自由文本保留 `Args.Rest` 原文。无参数的 `params.Role` 按 `main`＋`user` 查询最近的 `time`，没有记录返回用法错误，缺字段返回普通错误，已存字段的 `null`、空值和 BSON 类型不自动补齐或改写。参数函数不擅自加授权、机器人归属过滤或缓存。`绑定角色` 自身要求有参数，所以不会用最近绑定替代缺参。

绑定先统计当前群、当前用户除目标 `server`＋`name` 之外的记录，达到 25 个时直接返回原提示；随后抽取 ticket/node，请求 `/role/detail`，业务数值状态 200 时取得必需的 `roleId`、`globalId`、`forceName`。按 `main`＋`user`＋请求的 `server`＋`name` upsert，设置 `role_id`、`global_id`、`school`、`time`；保留大整数、原值类型、null、嵌套资料及其他已有字段。重复绑定刷新资料和时间，不增加名额。错误、取消、回复失败均经过现有执行与报告边界，保留底层原因且不重复写入。

查看仅列出本群当前用户的记录，按 `time` 降序，显示 `服务器·角色名[门派] MM-DD HH:MM`。无记录保留原绑定提示。以下原行为已查证并保留，不应在后续步骤中顺手改掉：

- Python 绑定使用本地无时区 `datetime.now()`，PyMongo 按 UTC 钟面值编码；Go 写入和读取同样的钟面值。历史数值时间戳按秒和运行环境本地时区显示，未迁移或重写历史时间。
- 计数、查询和写入相互独立，并发可能超过 25 个，没有事务或进程内锁。回复失败保留已完成的写入；不能据取消错误断言已发出的写入一定未落库。
- 保留原成功文案“角色绑定成功，奇遇发生时会自动提醒你”。**S3.5 没有实现奇遇推送**。上限提示中的删除命令也尚未实现，归下一步 S3.6。

新增 59 组参数、78 组完整命令流程的 Python 实际运行对照。生成时只固定绑定用的本地时钟，使用真实 moemoe 0.0.9、PyMongo 4.17.0、HTTPX 0.28.1 和隔离 MongoDB 8.0.38，保存实际读写、HTTP、回复与最终文档。更新/最终记录另外保存原始 BSON 十六进制，避免浮点格式差异和普通对象被 Extended JSON 误解释；只忽略 MongoDB upsert 的顶层字段顺序，嵌套值与类型继续精确比较。五个 Python 源文件哈希与当前来源一致。[样本来源](../new/seasun/testdata/README.md#paramsjson-与-rolesjson)

额外回归包括真实数据库 code 121、计数/写入前取消、回复失败保留数据、并发两次绑定和 JSON 重复字段。实际应用入口核对两个命令及三个别名、严格引号错误、群服务器联动、查询/总开关关闭、UID 可用、重复刷新、停机取消上游且不继续写入。服务器映射与群读取的原测试随实现迁入参数包，原 12 份样本逐字节不变。[参数测试](../new/seasun/src/common/params/params_test.go) · [角色流程](../new/seasun/src/app/group/role_test.go) · [写入边界](../new/seasun/src/app/group/role_boundary_test.go) · [应用入口](../new/seasun/role_integration_test.go)

验证结果：

- 实际 seasun 目录执行 `go test -count=1 -timeout=90s ./...`：**1,347 个测试及子测试通过，零失败、零跳过**。原 1,195 项逐名保留。根包 220、授权 34、群设置 520、业务查询 76、公共 21、命令 211、参数 156、HTTP 查询 109。
- moemoe 全量测试 **437 项通过**；两个模块 `go vet ./...` 通过。业务 `gofmt -l .`、`go mod tidy -diff` 无差异，生产依赖不包含 `internal/testutil` 或 `internal/testrobot`。
- 从实际业务目录编译并更新根目录 Windows/amd64 [seasun.exe](../new/seasun/seasun.exe)。交付程序通过 `-h`、缺失配置错误、现有 JSON 配置格式、隔离认证 MongoDB、HTTP 403/404、Ctrl+Break 返回 0 和端口释放检查。
- 定向 `go test -race` 在 runtime/cgo 编译阶段被本机 MSVC D8021 `/Werror` 阻断，**没有完成竞态检测**。没有联调真实 QQ、真实业务上游或正式数据库，没有部署、切换服务或提交。

交接后的下一步是 **S3.6：删除角色、清空角色**。收到用户开工指令后先重读铁律，再核对 Python `plugin/manager.py` 的对应实际定义、别名、权限、参数、删除范围与返回语义；复用本步共用参数和命令执行能力，验证只操作当前用户应能管理的记录。不要提前接入全部角色查询、奇遇推送或 S3.7 开服查询。下一轮不要依赖系统临时目录的生成器或日志，正式源码、必要样本、测试、README 和本节已保存在项目中。
