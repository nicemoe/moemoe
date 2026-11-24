# seasun UID 小范围接入

本示例迁移 seasun 的真实 `UID` 命令，供调用方注册到 Go 库 moemoe。示例代码独立放在 `examples/seasun`，核心包不依赖此包；没有启动程序、配置读取、数据库、截图或部署逻辑。原 Python seasun 项目未修改，未切换线上服务。

## 注册

调用方在初始化 HTTP 服务时注册，`accessToken` 和 `mux` 由调用方提供：

```go
import (
    "moemoe"
    "moemoe/examples/seasun"
)

backend := moemoe.NewServer(accessToken)
if err := backend.OnCommandWithAliases("UID", []string{"uid", "openid", "GID", "gid"}, seasun.Identity); err != nil {
    return err
}
mux.Handle("/robot", backend)
```

`moemoe` 是当前模块名，正式仓库导入路径尚未确定。HTTP 服务和 `backend.Close()` 由调用方统一管理，`Close` 在回调外执行。

新服务默认只使用 `/` 前缀且没有昵称；需要其他前缀或昵称时，在调用方使用 `SetCommandMatching` 显式设置。本示例不读取 seasun 的运行配置。

`OnCommandWithAliases` 一次注册主名和所有静态别名。任意名称已占用，或本次列表包含重复名称，整次注册失败，不留下部分注册。它沿用 Python moemoe 的 `Registry.add`；已有 `AliasCommand` 则沿用动态追加时警告并跳过无效或冲突名称的规则。

## 已迁移的行为

主命令为 `UID`，别名为 `uid`、`openid`、`GID`、`gid`，大小写敏感。命令忽略参数，包括多余参数和未闭合引号；没有为它增加参数解析或拒绝规则。

命令发送一条文本，顺序和格式如下：

```text
机器人：{name}（{id}）
机器人 openid：{openid}
群 openid：{group_openid}
发言人 openid：{user_openid}
```

发言人由 `event.UserOpenID()` 取得，使用 `author.id`，为空才使用 `member_openid`，与会话匹配共用相同规则。机器人名称和 openid 来自当前事件的 ready 快照；尚未 ready 或值为 null 时使用框架提供的空字符串，与此命令的 Python 表现一致。

原命令注册为 `GROUP`、`to_me=True`，无群授权或其他业务检查，拒绝时不回复。当前示例只在已支持的 `GROUP_AT_MESSAGE_CREATE` 上运行，私聊事件不触发命令。未实现普通群消息、通用权限谓词或拒绝处理器；第 8.3 步仍待迁移。

发送失败时，示例按 seasun 的 `common.report` 选择一次业务提示：

| 平台错误码 | 提示行为 |
|---|---|
| `40034141` | `该图片内容无法发送，请联系管理员` |
| `40034006` | `该消息内容无法发送，请联系管理员` |
| `40054002`、`40034105` | 不再发送提示 |
| 其他错误 | `出了点问题，已经记下来了` |

错误码先取 `err_code`，其值按 Python 判断为空时才取 `code`，不将字符串转为数字。若选中的错误码为数组或对象，原 Python 错误处理器会失败且不发送提示；Go 示例返回原调用错误和“无法选择异常提示”的错误，同样不发送提示。操作已取消时不再发提示。错误提示本身发送失败时保留两次调用的错误，不重复尝试。

这些文案仅属于调用方示例。原始错误仍返回框架，由回调边界记录一次；核心库不按平台错误码自动回复群消息。

## 来源与本地验证

实现依据用户本地 seasun 的以下源码：

- `plugin/activate/__init__.py` 的 `identity` 注册与入口。
- `plugin/activate/content.py` 的 `content.identity` 身份文本。
- `plugin/common.py` 的 `on_command`、`report`，以及 `plugin/outgoing.py` 的纯文本路径。
- `plugin/package.py` 的命令异常声明；命令匹配、权限和协议发送使用安装版 `moemoe 0.0.8`，其许可证保留于项目根目录的 `LICENSE.moemoe`。

`testdata/seasun_identity.json` 保存 33 组输入和实际 Python 执行结果，并记录上述五个 seasun 源文件的 SHA-256。生成时只提取所需原始定义，在隔离的 Moemoe 实例上执行，发送接口由本地对象模拟，数据库访问会直接失败；未导入 seasun 项目入口、读取真实配置、访问数据库或调用 QQ。临时生成脚本位于系统临时目录，不是本项目的运行依赖。

根目录的 `TestSeasunIdentityMatchesPythonReference` 使用同一批输入，经本地 WebSocket 调用此示例，比较请求顺序、正文、路径、被动凭据字段和失败行为；同时检查原始调用错误可取回、额外发送未发生、错误只在框架边界记录一次。Go 回归只读取已保存的 JSON，不需要安装 Python 或 seasun。

样本覆盖主名与四个别名、参数忽略、昵称和空前缀、发送者标识优先级、事件先于 ready、未匹配与私聊不触发、平台错误码优先级和类型、协议端失败及提示发送失败。验证只覆盖当前群 @ 事件接入范围，不代表原 seasun 已完成 Go 迁移或真实群内验收。
