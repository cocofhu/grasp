# 2026-12-16 工作流补充测试判定、重接和 Agent 切换

- 日期：2026-12-16
- 范围：`server/cmd/server`、`server/internal/{engine,soloflow,solo,sandboxops/resident}`
- 做了什么：主回合派发失败后仍先检查本次访问的补充判定。重接和工具初始化共用一次会话读取，临时读取失败时保留原回执并延后恢复整个队列。引擎写入失败产物与 MCP 写入分别使用独立的存储适配器。切换时按节点快照准备和连接 Agent，在同一事务中保存名称和语言，回滚时使用旧连接的语言。
- 为什么：自动重试写入的新版本可能掩盖失败测试。重接前的临时故障可能误结算仍在运行的回合。回合结束后引擎仍需保存错误信息，下一节点也需要按自己的语言重连。
- 如何验证：在 `server` 下运行 `go test -count=3 -run 'TestWorkflowEngineWritesRunError|TestUseSoloAgent|TestWorkflowAgentHandoff|TestSessionPartialReviewVerdict|TestWorkflowRecoveryReadFailures|TestWorkflowRecoveryReattachesClaimed|TestWorkflowFrozenAgentLanguages' ./cmd/server ./internal/engine ./internal/soloflow/session ./internal/sandboxops/resident`，覆盖补充测试通过与失败、读库故障与顺序恢复、迟到写入、跨语言切换与连接或保存失败回滚。
