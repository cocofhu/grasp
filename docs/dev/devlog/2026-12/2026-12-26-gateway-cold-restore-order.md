# 2026-12-26 Gateway 确认先到的旧冷恢复请求（#1811）

- 日期为 2026-12-26。
- 范围包括 `sandbox-gateway/gateway/internal/{driver,service}`、`sandbox-gateway/RUNNER.md` 和 `CHANGELOG.md`。
- 连续两次冷恢复超时后，第一轮可能先取得资源名。原来的检查只认最后一次操作，导致旧 Secret 和 PVC 阻塞重试。删除未就绪的 Deployment 后如果清单查询失败，下次启动还会把已删除的请求重新记为在途。
- Gateway 按资源类型、操作记录、实例归属和已记录的 UID 识别旧对象。只有本轮就绪且绑定匹配的 Deployment 能确认启动。清理前先将观察结果写入 PostgreSQL，再按所见 UID 和资源版本删除 Deployment。重试使用新凭据、原工作卷和更新后的未决请求清单。
- 在独立的本地 PostgreSQL 16、Redis 7 和 Kubernetes fake client 上运行 `TestColdEarlierCommitBeforeRetry`、`TestColdRepairConfirmationPrecedesRemoval` 和 `TestColdRetryAfterInventoryOutage`。修复前三项均失败，修复后全部通过。用独立连接在删除时读取确认记录，模拟拒绝写入、首次查询未命中和删除后清单暂不可用。旧 Secret、PVC、就绪及未就绪 Deployment 先到时，第三次启动均成功。取消后再提交第二轮请求，清理完成后数据库记录和资源均已移除。首次创建、正常恢复及本轮就绪接管回归通过。未连接真实集群。
- 首轮复审补充了跨步骤超时。第一轮 Deployment 迟到，第二轮更新同一 UID 的 Secret 超时且未提交。此时 Secret 仍使用第一轮凭据，按第二轮绑定核验会挡住第三次启动。Gateway 在轮换前核实并保存原 Secret 的资源版本和公开绑定标识。原绑定仅能用于清理与其操作 ID 匹配的旧 Deployment，接管就绪实例仍须匹配本轮绑定。
- `TestColdEarlierDeploymentBeforeSecretUpdate` 在修复前对就绪、未就绪两种情况均报前置资源不匹配。修复后第三次启动使用新绑定，PVC 的 UID 保持不变，第二轮未决更新仍指向原 Secret。另用 `TestColdEarlierDeploymentRejectsChangedSecret` 和 `TestColdEarlierDeploymentInterruptedRepair` 验证拒绝归属、操作号、UID、版本或运行绑定不符的对象，以及清理受阻后重试和取消均无残留。
