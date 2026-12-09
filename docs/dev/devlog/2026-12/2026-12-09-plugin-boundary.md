# 2026-12-09（插件可依赖的核心接口与稳定性承诺）

- 日期：2026-12-09
- 范围：`server/internal/archguard/plugin_rules_test.go`、`server/internal/archguard/plugin_behavior_test.go`、`docs/dev/feature-plugins.md`、`plugins/reference/README.md`
- 做了什么：archguard 的插件导入规则改为三类可导入的核心包：所有插件都可导入的平台包（插件契约 `internal/plugin`、`internal/apperr`、`internal/lang`，以及维护者确认开放的 `internal/prompts`、`internal/conversationwire`），`coreModules` 中声明模块的 `api` 包，以及 `provides` 中声明扩展点的定义包。新增检查：`coreModules` 中的每个模块都必须实际被导入。`plugin.yaml` 的 `coreModules` 与 `provides` 因此成为插件所用核心能力的准确声明，不另设字段。`feature-plugins.md` 写明可依赖的核心接口和第一阶段的稳定性承诺（改动公开接口须在变更记录中单列 “Plugin API” 一条，删除或改变导出标识符前先标记 `Deprecated` 并至少保留一个小版本）。
- 为什么：插件与服务端进程权限相同，此前没有界定插件能依赖哪些核心包，审阅时看不出插件会用到哪些能力，外部插件作者也不知道能依赖什么（#1657）。
- 如何验证：`go test ./internal/archguard`，新增的导入用例覆盖平台包、`internal/models`、扩展点定义包和模块实现包，未使用声明用例覆盖报告与通过两种情况。
