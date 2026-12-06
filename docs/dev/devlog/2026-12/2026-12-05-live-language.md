# 2026-12-05（Live 请求与会话文字按节点语言生成）

- 日期为 2026-12-05。
- 范围涵盖 `server/internal/models/live.go`、`engine/live.go`、`engine/finish.go`，新增 `prompts/locales/<lang>/live.json`。
- Live 变体请求、聊天消息的 Live 上下文、仅评论上下文、聊天气泡、会话摘要、失败原因和默认需求都按会话所属节点的语言生成；语言由 `Engine.nodeLanguageOf` 从 Run 图读取节点冻结的语言（只查 `graph` 列）。`live_update` 校验和界面输入校验改为目录错误。动作名称沿用 Live 覆盖层的英文标签。
- 英文请求标题为 `## Live variant request` / `## Live context`，与英文预览契约一致；`isLiveTurn` 的中文标题识别只用于旧版本留下的待处理回合，新回合使用结构化的 `LiveTurn`。
- 英文气泡保留 `Live · ` 前缀，前端靠它识别 Live 生成的回合；测试锁定这一点。
- 中文逐字不变：两份差分测试覆盖 115 处调用点；原有断言中文的 Live 测试全部通过。
- 验证：Go vet 与全量测试；`i18nguard` 基线 `models` 139→44、`engine` 215→183。
