# 2026-12-26 将历史工具参数解析移出公共消息包

- 日期　2026-12-26
- 范围　`plugins/conversation`、`plugins/agent-loop/history`、`plugins/reference/tools`、`plugins/mcp/api`。
- 做了什么　`get_history` 和 `read_reference` 共用会话插件的 `historyargs.Parse`。引用工具先校验 `ref`，再通过工具接口将其从参数副本移除。会话请求继续负责分页默认值和范围校验。执行侧直接使用会话请求类型，删除 `mcp/api.HistoryRequest` 别名。
- 为什么　#1816 的精确整数解析只在工具入口使用。公共消息包引入 Agent 工具包会让队列等其他消费者也依赖它。
- 如何验证　对比修正前后的 `go list -deps -test ./plugins/conversation/queue`，依赖从 438 项降至 437 项，只移除了 `plugins/agent/api/tool`。运行 `go test ./internal/archguard ./plugins/conversation/api/historyargs ./plugins/agent-loop ./plugins/agent-loop/history/... ./plugins/mcp/... ./plugins/reference/tools` 和 `go run ./cmd/gen-plugins -check`，核对精确整数、六页快照、权限刷新、引用游标和生成装配。
