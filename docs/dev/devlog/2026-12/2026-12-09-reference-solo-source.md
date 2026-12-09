# 2026-12-09（Solo 会话引用来源搬进插件，插件在核心服务之后加载）

- 日期：2026-12-09
- 范围：`plugins/reference/server/`、`server/cmd/server/main.go`、`server/internal/solo/`、`server/internal/soloflow/session/`、`server/internal/history/internal/app/`、`server/internal/reference/api/`、`server/internal/runtime/`、`server/internal/workspacechanges/`、`server/internal/plugintest/`、`server/internal/conversationwire/`
- 做了什么：
  - #1655 第 3 步。Solo 会话来源的搜索、准备、固定、展示和读取移入插件的 `solo_actions.go`。新增核心能力槽 `soloapi.References`（由 Solo 记录提供：候选会话、引用目标、固定锚点）和 `soloapi.ReferenceHistory`（Solo 服务的会话摘要加会话历史的读取）。插件 `coreModules` 增加 `solo`，清单中 `reference` 依赖 `solo`。
  - 组合根调整启动顺序：先创建核心服务，再填入能力槽、加载插件，按插件选择设置工作区改动的轮次快照，最后启动引擎调度器。运行时注册表新增 `SetWorkspaceChanges`，在加载插件后设置。
  - 单个回合的工作区对比逻辑从 `runtime` 移到 `workspacechanges.Turn`，`runtime` 包行数仍在上限内。
  - `refapi.Bindings` 的全部字段与 `MergeBindings` 按稳定性承诺标为 `Deprecated`；`Bind` 不再读取传入的值。核心不再提供 `ReferenceBindings`。
  - 候选会话的 JSON 结构移到 `conversationwire.SoloCandidate`，字段与标签不变。
- 为什么：五类引用来源都只依赖核心能力槽，新增来源只需改插件，最小构建不含任何来源实现。插件在核心服务之后加载，能力槽都由真实服务填入，回合执行前装配已完成。
- 如何验证：服务端 `go test ./...`、插件模块测试（含 5 个来源的契约测试）、Solo 上下文金样测试通过；archguard（插件导入、模块依赖、包行数、API 宽度）、docguard 通过；最小构建编译与测试通过。引用相关的 JSON 快照与断言未改。
