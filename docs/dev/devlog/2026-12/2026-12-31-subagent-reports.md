# 2026-12-31（补齐子智能体的答复和统计信息）

- **日期**　2026-12-31
- **范围**　`sandbox-gateway/sandbox/internal/provider`、`plugins/conversation/web`、`plugins/conversation/locales`、`web/src/plugins/api/shared`、`web/e2e/projects.spec.ts`、`docs/content/help/grasp-tool.md`
- **做了什么**　在原有一秒总预算内并发读取 Codex 子任务记录。运行中收到追加消息时，仍允许读取归属明确的唯一回合。复用线程、多页历史或根回合不匹配时不补读答复。优先使用子线程、回合和根回合都匹配的 `turn_token_usage`，独立处理子线程用量通知，保持主回复计量不变。详情和统计面板共享耗时格式。旧事件使用首次运行和首次结束的时间，缺少答复或用量时明确提示。
- **为什么**　子任务状态和公开答复分开送达。一次读取超时可以耗尽其他任务的时间。原有前端只把更新时间传给消息，无法显示子任务的用时和用量。
- **如何验证**　使用本地模拟模型核对 Codex 记录格式。运行 `go test -race ./internal/provider/...`、聊天和时间线单测以及 Playwright 的 `subagents reuse` 用例，覆盖追加消息、慢任务、重复用量、缺少答复、历史回放和切换详情。
