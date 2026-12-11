# 2026-12-11（恢复后的工作流排队等待沙箱配额）

- 日期：2026-12-11
- 范围：`server/cmd/server`、`server/internal/engine`、`server/internal/run`、`server/e2e`。
- 做了什么：会话端口区分沙箱配额已满和 Agent 执行失败。调度释放执行名额，将运行连同原节点记录重新排队，并在短暂退避期间继续调度其他运行。首个节点的执行时限从会话绑定开始计时。
- 为什么：控制面重启后，前一条工作流恢复并完成即可释放执行名额，其驻留沙箱仍占用配额。队中下一条工作流随即遇到容量限制，原实现将其计为 Agent 失败，并耗尽重试。旧镜像在固定配额的 Docker 测试中报告 `The sandbox limit (1) is reached`。
- 如何验证：`TestSessionAdmissionRequeuesAfterRestartWhenCapacityIsFull` 验证保留原节点、零重试预算、退避和恢复后只投递一次。Docker 的 `TestRestartReattach/session_default` 在提高配额前等待队中运行实际碰到限制。该用例和 `legacy_opt_out` 一起运行。
