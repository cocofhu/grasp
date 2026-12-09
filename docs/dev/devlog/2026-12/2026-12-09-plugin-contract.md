# 2026-12-09（通用的服务端插件契约，@ 引用只构造一次）

- 日期：2026-12-09
- 范围：`server/internal/plugin`、`server/internal/reference/api`、`plugins/reference/server/module.go`、`server/cmd/gen-plugins`、`server/cmd/server`、`server/internal/plugintest`、`server/internal/soloflow/session`、`server/internal/history`、`server/internal/archguard/plugin_rules_test.go`、相关测试与文档
- 做了什么：新增 `internal/plugin`：`Plugin` 接口（`Name`、`Register(*Host)`）、组合根持有的 `Host`（`Start`、`Stop`、`OnStart`、`OnStop`）和按 Go 值区分的类型化 `Slot`，同一个槽只允许一个插件提供。`gen-plugins` 改为生成插件列表 `featurePlugins()` / `plugintest.Plugins()`。`@ 引用` 删除包级的 `RegisterFactory` 和 `NewModule`，改由 `refapi.Implementation` 槽提供实现，`refapi.Bind` 在没有插件时返回原有的不可用服务。Solo 会话和会话历史不再各自构造引用服务，改为通过 `ReferenceBindings()` 提供各自负责的操作，组合根用 `refapi.MergeBindings` 合并后只构造一个实例，再通过 `UseReferences` 注入两者；会话历史提前创建，它需要的 Solo MCP 绑定在预览服务就绪后接上。原先依赖全局注册的 10 个测试改为用 `plugintest.UseReferences` 显式装配，断言不变。archguard 允许插件导入插件契约包 `internal/plugin`。
- 为什么：原机制只能承载 `@ 引用` 一个插件，第二个插件需要在核心再造专用的全局注册入口；同一功能在两处各构造一份实例（#1654）。
- 如何验证：`go test ./...`；插件模块 `go vet` 与 `go test`；`gen-plugins -check`；最小清单下生成、构建并运行 CI 最小构建作业中的测试。
