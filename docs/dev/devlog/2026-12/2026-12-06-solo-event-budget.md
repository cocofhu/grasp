# 2026-12-06（Solo 长回合不再在 6000 帧处截断时间线）

- 日期：2026-12-06
- 范围：`server/internal/services/solo_events.go`、`solo.go`、`solo_turn.go`、`solo_queue.go`，`web/src/lib/solo/acpTurn.ts`
- 做了什么：Solo 保存回复时间线时，把连续的同类文本片段（`agent_thought_chunk` / `agent_message_chunk`，且只含 `type`、`text`）合并成一帧。原来按帧计数的 `soloMaxEvents = 6000` 改为两项预算：文本最多 8 MiB，工具调用、计划等其他会话更新最多 20000 帧。`prompt_begin`、`prompt_done`、`user_steer` 等控制帧始终保留。超出预算时，时间线末尾追加 `events_truncated` 帧，并记一条 warn 日志。回合进行中的快照（`PreviewLiveReply`）读同一份合并结果。前端发现时间线带截断标记，或者正好是旧上限的 6000 帧时，用回复的 `content` 补上缺失的文字。
- 为什么：每个流式片段只有几个 token。推理强度高的长回合约 10 分钟就会达到 6000 帧，之后的工具调用、补发消息和最终回复都被静默丢弃（#1475）。重新打开页面后只能看到前半段；Agent 重建历史时，也会缺少后面的工具结果和补发消息。这个上限最初在 #908 引入，`609a0848d` 曾改为事件日志，#1203 回滚时又带了回来。
- 如何验证：新增 Go 单测，模拟 12026 帧的长回合，断言保存后不超过 30 帧，且 `sandbox.AggregateFrames` 和 `sandbox.Reply` 对合并前后的帧给出完全相同的结果。端到端用例走 `onAcp` 到保存的完整路径，在旧实现上失败（只保存了 6000 帧）。预算用例断言补发消息和回合结束帧不会被丢，截断标记记录的数字准确。前端用例覆盖旧数据和新标记两种截断，以及不补全的情况。用会话 `08cd3dfc` 的真实数据验证：前端补全后，回复文本与 `content` 完全一致。server golangci-lint、vet、全量测试、核心覆盖率 90.8%，web lint、vue-tsc、全量单测（行覆盖率 91.53%）和构建均通过。
