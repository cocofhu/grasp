# 2026-12-26 清理 HTTP 路由重复注入并复核 MCP 工具装配

- 日期：2026-12-26
- 范围：#1845，`plugins/{http,identity,projects,agent,conversation,mcp}`、`cmd/grasp`、`internal/e2e`。
- 做了什么：Identity 挂载时绑定账户公钥处理器，去掉 HTTP 三个同名转发。Projects 的仓库目录、Agent 的目录和版本请求直接使用各自的路由输入。Conversation 路由从 `conversation.notifications` 接收通知服务，复用已登录用户名与统一错误写入。HTTP 构造输入从 19 项减至 17 项，移除了仓库和通知。HTTP 保留 Agent 有效模型查询及安装包导入导出所需的四个方法。
- 为什么：原有回调会先从 HTTP 取目录，再被路由输入覆盖。共享的登录、审计、活跃会话计数和错误响应仍有调用方。SSH 状态需要管理员和公钥检查，Web 需要嵌入策略。MCP 的 `ToolInputs` 由生成代码填充，`InstallTools` 校验提供方和工具顺序，预览和引用工具还需复核会话。
- 如何验证：在临时 SQLite 和本地 HTTP 服务上运行 `go test ./plugins/http/handlers ./plugins/http/router ./plugins/mcp/host ./cmd/grasp -run 'SSHKey|CompiledSSH|Notification|M4Repository|M4Agentcatalog|InstallationAgents|PreviewModelCatalog|RoutesContract|ProductionToolRegistry|CompiledRuntimeBindings' -count=1`。公钥隔离、通知错误、目录快照和服务绑定通过。用 `go run ./cmd/gen-plugins -manifest <清单> -product <临时目录>` 对照改动前后的产品清单、OpenAPI、挂载表和工具表。完整产品保持 210 条路由和 6 个提供方的 15 个工具，核心产品为 154 条路由和 4 个提供方的 6 个工具。
