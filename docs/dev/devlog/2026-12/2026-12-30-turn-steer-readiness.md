# 2026-12-30 随回合确认同步队列控制状态

- 日期为 2026-12-30。
- 范围包括 `plugins/agent-loop/execution/session`、`plugins/conversation/queue`、`plugins/conversation/web` 和 `plugins/sandbox/gateway/acp`。
- Worker 确认接收且控制目标已安装时才进入运行阶段。重新观察原操作时先退回准备阶段，接回后再发布能力。订阅快照保存当前执行代次的最新阶段，列表与详情批量核对阶段记录和有效租约。
- 准备连接、执行连接和网页详情请求的返回顺序都可能改变。网页按当前回合的事件和订阅快照决定是否启用插入，重放旧帧不会覆盖快照。没有已确认的活动回合时禁用停止按钮。
- 用 `TestSteerReadinessFollowsTurnReceipt` 阻塞首次接收和重新观察回执，在两个控制端核对快照、详情和一次原生插入。用 `TestPhaseProjectionFollowsLeasePastReplayCursor` 和 `TestPeerSteerReadinessTracksActiveLease` 检查缓存淘汰、租约过期和接管时保留回复、重置控制状态的行为。用 `useConversationChat.test.ts` 和 `ConversationPane.queue.test.ts` 覆盖详情晚到、断线及仅有等待项的状态。
