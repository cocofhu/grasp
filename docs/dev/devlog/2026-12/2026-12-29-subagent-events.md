# 2026-12-29（随父回合记录子智能体进度）

- 日期：2026-12-29
- 范围：sandbox-gateway/sandbox/internal/provider、plugins/sandbox/gateway/acp、plugins/agent-loop/execution/session
- 做了什么：Codex、Claude Code、Cursor SDK 和 OpenCode 在有明确关联的情况下发出 `sessionUpdate=subagent_update`。载荷 `subagent` 包含 `version=1`、`id`、可选的 `runId` 和时间。状态、名称、公开任务和结果按快照合并，工具按 `toolId` 更新。文本先脱敏再限长。无法确认轮次的结果不补读。沿用父回合的事件序号、权限和归档。
- 为什么：原生子任务不具备独立的 Grasp 会话身份。子任务的消息与工具进度混入父回复会破坏正文和链接，也无法在接管后还原任务状态。
- 如何验证：在 sandbox-gateway/sandbox 运行 `go test -race ./internal/provider/...`。在根目录配置测试数据库和 Redis，运行 `go test -race ./plugins/agent-loop/execution/session -run 'TestSubagentArchive|TestTurnStream(OrderAndResume|Takeover|LongTakeover)$'` 并检查父回复链接与回放顺序。
