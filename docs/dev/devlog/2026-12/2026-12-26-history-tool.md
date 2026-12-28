# 2026-12-26 会话工具独立装配聊天历史

- 日期　2026-12-26
- 范围　`plugins/agent-loop`、`plugins/conversation`、`plugins/agent/api/tool`、`plugins/mcp`、`plugins/reference/tools`、`cmd/grasp`。
- 做了什么　Agent Loop 复用执行侧的 `BindingLookup.History` 和原消息库，生成的装配代码将 `GetHistory` 直接绑定到会话工具。移除 MCP Host 的历史提供者、请求转发和消息类型别名。会话侧统一校验历史和引用的分页参数。精确整数解析继续由页大小与预览端口共用。
- 为什么　#1816 要求在预览启动前读取当前会话。Host 负责凭据、授权、分发和审计。读取前复核令牌，引用工具与 HTTP 下载单独绑定已附加引用的查询。消息、游标和授权范围保持不变。
- 如何验证　在仓库根目录运行 `go test ./plugins/agent-loop ./plugins/agent-loop/history/... ./plugins/mcp/host ./plugins/agent-loop/execution/session ./plugins/http/handlers -count=1 -run '^Test(MCPWithoutPreview|HistoryRechecksBearerAfterGrantLookup|ConversationHistoryIsolatesCurrentContextAndCursor|ReadReferenceUsesPinnedSnapshotAndOwnCursor|ConversationContextTextMatchesGolden|WorkspaceToolsRPC|ConversationResourcesUseCurrentOwnedSandbox|ArtifactFileMCPDeliveryAndHTTPRange)$'`。临时 SQLite 和本地 MCP HTTP 测试覆盖空会话、摘要、按 `limit=50` 连续读取六页原文、翻页期间写入新消息后快照不变、失效快照和同沙箱跨会话拒绝。回归检查覆盖凭据轮换、引用、工作区和产物交付。
