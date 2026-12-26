# 2026-12-26 Gateway 重装前记录 Secret 的写入方式和目标（#1813）

- 日期为 2026-12-26。
- 范围包括 `sandbox-gateway/gateway/internal/driver/kubernetes`、`sandbox-gateway/gateway/internal/service`、`sandbox-gateway/RUNNER.md` 和 `CHANGELOG.md`。
- 重装曾先尝试创建 Secret，遇到同名对象再更新。只有收到超时错误后才补记更新目标。副本在响应前退出时，接管者会把条件更新当成仍可能迟到的新建请求。
- 重装复用首次创建和冷恢复的写前检查点。查无 Secret 才创建，已有对象先核对归属和原身份，把重装操作号、资源类型和目标 UID 一起存入 PostgreSQL，再按 UID 和资源版本更新。复用工作卷时跳过写入检查点，下一步清空上一步的 UID。保存失败即停止，保留上一次成功保存的记录。
- 使用 Kubernetes fake client、合成对象及本地临时 PostgreSQL 16、Redis 7 运行 `TestReinstallSecretTimeoutSeparatesCreateAndUpdate`、`TestReinstallStopsAtFailedCheckpoint` 和 `TestCancelInterruptedReplacement`。修复前，更新请求发出时记录的 UID 为空，指定更新目标的检查点也没有触发。修复后，原 Secret 未变更时不能确认写入，响应丢失后按操作号确认。另一副本能安全取消中断的更新，继续跟踪可能迟到的创建，拒绝删除同名替换对象。未使用实际集群或实际凭据。
