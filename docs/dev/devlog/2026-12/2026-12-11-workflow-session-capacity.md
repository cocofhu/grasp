# 2026-12-11（恢复后的工作流排队等待沙箱配额）

- 日期：2026-12-11
- 范围：`server/cmd/server`、`server/internal/engine`、`server/internal/run`、`server/internal/soloflow`、`server/internal/sandboxgw/acp`、`server/internal/sandboxops/resident`、`server/e2e`。
- 做了什么：在引入会话执行的阶段，用已持久化的操作 ID 接回仍在执行的沙箱回合。会话端口区分沙箱配额已满和 Agent 执行失败，调度释放执行名额并保留原节点记录。首个节点的执行时限从会话绑定开始计时。
- 为什么：重启前发出的回合可能仍在沙箱执行，按稳定的操作 ID 接回才能保留原结果和副作用。前一条工作流恢复并完成后，其驻留沙箱仍占用配额。队中下一条随即遇到限制，原实现将其计为 Agent 失败并耗尽重试。旧镜像在固定配额的 Docker 测试中报告 `The sandbox limit (1) is reached`。
- 如何验证：`TestSessionAdmissionRequeuesAfterRestartWhenCapacityIsFull` 检查零重试预算、保留原节点和恢复后只投递一次。Docker 的 `TestRestartReattach/session_opt_in` 验证原回合在同一沙箱只执行一次，以及后续运行在提高配额前进入等待队列。`legacy_opt_out` 验证旧引擎的恢复。
