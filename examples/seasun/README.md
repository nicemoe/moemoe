# seasun 示例已迁入独立项目

2026-11-25，在 S1.2 中经用户确认，UID 业务实现、失败提示、业务回归与 33 组 Python 对照样本已迁入独立的 [seasun Go 项目](../../../new/seasun/README.md)。

原 `moemoe/examples/seasun.Identity` 不再提供；调用方应使用独立业务项目的命令入口。本目录仅保留迁移说明，不保留第二份业务实现。moemoe 核心的 Command、RegisterCommand、MessageEvent 等导出接口没有改变，也没有反向依赖 seasun。

迁移后的实现见 [identity.go](../../../new/seasun/src/app/auth/identity.go)、[注册汇总](../../../new/seasun/commands.go)、[业务命令流程](../../../new/seasun/src/common/command/command.go) 和 [失败提示](../../../new/seasun/src/common/command/report.go)。样本来源、原始版本标签及验证范围见 [testdata/README.md](../../../new/seasun/testdata/README.md)，历史第 10 步记录仍保留在 [HANDOFF.md](../../HANDOFF.md)。
