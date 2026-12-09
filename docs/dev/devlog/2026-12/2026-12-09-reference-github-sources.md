# 2026-12-09（GitHub 引用来源搬进插件）

- 日期：2026-12-09
- 范围：`plugins/reference/server/`、`server/internal/codehosting/api/`、`server/internal/conversationwire/`、`server/internal/reference/api/`、`server/internal/soloflow/session/`、`server/internal/history/internal/app/`、`server/internal/mcp/`、`server/internal/plugintest/`、`server/cmd/server/main.go`
- 做了什么：
  - #1655 第 2 步。GitHub Issue、PR、Discussion 的搜索、准备、展示和读取提示从 Solo 服务与会话历史移入插件的 `github_actions.go`。
  - 新增核心能力槽 `hostingapi.GitHubReferenceCapability`：共用的 GitHub 引用客户端，以及按会话仓库挑选沙箱会使用的凭据。组合根在加载插件前用凭据解析和项目查询构造它（与沙箱使用的来源相同）；插件 `coreModules` 增加 `platform`。
  - 读取提示用的 `ReferenceHintError` 移到 `conversationwire`，`mcp` 保留同名别名。
  - `refapi.Bindings` 的 `Issue`、`Pull`、`Discussion` 按稳定性承诺标为 `Deprecated`，插件不再读取。
  - `plugintest.UseReferences` 由实现 `GitHubReferences()` 的服务提供 GitHub 能力，Solo 服务的测试仍可用 `SetGitHubAPIForTest` 指向假 API。
- 为什么：新增或修改 GitHub 来源只需改插件；最小构建不再包含 GitHub 引用的实现。
- 如何验证：插件模块与核心的引用、Solo、会话历史、MCP、代码托管测试通过；archguard（插件导入规则）、docguard、gofmt、goimports、golangci-lint 通过；最小构建编译与测试通过。引用相关的 JSON 快照与断言未改；两个测试只调整类型与常量的引用位置。
