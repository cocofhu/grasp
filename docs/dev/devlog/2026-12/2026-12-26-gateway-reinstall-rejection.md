# 2026-12-26 Gateway 保留 Kubernetes 重装写入的拒绝原因（#1814）

- 日期为 2026-12-26。
- 范围包括 `sandbox-gateway/gateway/internal/{driver,service}`、`sandbox-gateway/gateway/docs/API.md`、`sandbox-gateway/RUNNER.md` 和 `CHANGELOG.md`。
- 重装写入被拒绝时，原驱动错误会拼入可能含提交值的提供方原文。服务层只保存通用提示，调用方无法区分配额不足和参数校验失败。
- 现在从实际操作确定 Secret、PersistentVolumeClaim 或 Deployment，只公开有效的 4xx 状态码和允许的原因。识别到配额拒绝时使用固定提示。原始错误和拒绝分类保留在错误链中。服务层读回检查点后仍使用本次派发的拒绝信息，保留已结束的操作标记及更早的未决写入。结果未知时的确认和重试流程保持不变。
- 在独立的本地 PostgreSQL 16、Redis 7 和 Kubernetes fake client 上用合成数据复验。修复前，`TestRejectionDetailsExcludeSubmittedValues` 发现错误中有模拟提交值，`TestReinstallExistingSecretAndRejection` 读回的三种拒绝提示相同。修复后两项均通过。另一副本能读到原拒绝，未重复写入，删除无需等待该次拒绝。
- F1 至 F8 累计 12 项顶层测试和 57 个子用例通过竞态检测。原清单中的 `TestSupersededDeploymentRequiresExactHistory` 对应 #1811 已落地的 `TestColdRepairRejectsUnrecordedGeneration`。F7 另跑 3 项顶层测试和 20 个子用例，全部通过，以上各组均无跳过。Gateway 覆盖率为 90.3%。未使用真实集群或实际凭据。
