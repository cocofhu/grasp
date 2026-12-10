# 2026-12-09（产物引用的实现搬进 @ 引用插件）

- 日期：2026-12-09
- 范围：`server/internal/plugin`、`server/internal/artifact`、`server/internal/conversationwire`、`server/internal/reference/api`、`server/internal/soloflow/session`、`server/internal/history`、`server/internal/plugintest`、`server/cmd/server`、`plugins/reference`、相关测试与文档
- 做了什么：按维护者选定的方案 A 建立核心能力目录：`plugin.NewHost()` 与 `Host.Load` 让组合根先提供核心能力槽再加载插件，第一个槽是产物模块 `api` 中的 `References`（搜索、读取记录、检查版本、打开文件），由 `artifact.References(db)` 提供，记录不存在时返回可用 `errors.Is` 判断的 `ErrReferenceNotFound`。产物引用的搜索、准备、固定和读取从 Solo 会话与会话历史搬到插件主包的 `artifact_actions.go`，候选的 JSON 结构、错误码与文案、读取页内容和下载脚本保持不变；修订号解析与“哪些类型内联正文摘录”移到 `conversationwire`，供核心和插件共用。`refapi.Bindings` 删除 `Artifact` 字段，插件声明 `coreModules: [reference, artifact]`；扩展点提供者 `source/artifact` 仍只负责展示。
- 为什么：维护者决定按“产物 → GitHub → Solo 会话”逐个把来源实现搬进插件，使新增来源只改插件（#1655）。
- 如何验证：服务端 `go test ./...`（`TestAdmissionConcurrentLimit` 在整套并发时出现一次已知的时序超时，单独连跑 3 次通过）；插件模块 `go vet`、`go test`，新增产物动作单测覆盖候选 JSON、三种错误、版本固定、删除标记和正文摘录；最小清单下构建与 CI 最小作业的测试通过；`gen-plugins -check`、`go mod tidy -diff`、archguard、docguard。
