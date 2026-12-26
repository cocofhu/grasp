# 2026-12-26 工作区和产物测试接入 MCP 会话绑定

- 日期　2026-12-26
- 范围　`plugins/agent-loop/execution/session/conversation_test.go`、`plugins/http/handlers/handlers_test.go`。
- 做了什么　两处公共测试装配把执行侧的 `BindingLookup.Scope` 注册到 MCP Host。会话测试沿用当前服务的成员检查，HTTP 测试复用登录账户的成员查询。各用例继续自行设置和撤销工具授权。
- 为什么　#1815 把注册移到 Agent Loop 的连接阶段。直接构造 Host 和 Resident 的测试不会经过这个阶段，导致已授权的工作区调用和产物写入、发送失败。精简配置下的工作区测试也使用同一装配。
- 如何验证　在仓库根目录运行 `go test -race -count=1 -timeout 25m ./plugins/agent-loop/execution/session ./plugins/http/handlers`，覆盖 `TestWorkspaceToolsRPC`、`TestConversationResourcesUseCurrentOwnedSandbox` 和 `TestArtifactFileMCPDeliveryAndHTTPRange`。核对正常调用、错误凭据、旧 Token 和跨用户访问的既有断言。
