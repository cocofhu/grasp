# 2026-12-26 Gateway 回收冷恢复失败后迟到的实例（#1812）

- 日期为 2026-12-26。
- 范围包括 `sandbox-gateway/gateway/internal/service`、`sandbox-gateway/gateway/internal/driver/kubernetes`、`sandbox-gateway/RUNNER.md` 和 `CHANGELOG.md`。
- 旧恢复或重装请求可能在新请求被拒绝后才创建 Deployment，也可能先占用同名资源，导致新请求冲突。原先巡检只处理正常停止的归档，失败归档里迟到的实例会持续占用资源。
- Gateway 在生命周期锁内重读记录，确认工作负载已释放且没有活跃的创建或重装请求。单机模式会把这类失败记录加入后续巡检。对已有明确失败结果的恢复，先核对命名空间、安装、沙箱和旧操作，再把观察到的 UID 写入 PostgreSQL，按 UID 和资源版本删除迟到的 Deployment。保留原错误、归档、Secret 和工作卷，等待用户显式启动。
- 在隔离 PostgreSQL 16 和 Kubernetes fake client 上运行 `TestFailedArchiveCollectsEarlierWrites`。冲突、明确拒绝和重装迟到三个场景在修复前都留下 Deployment，修复后均只删除一次，重复巡检不改写错误，显式启动沿用原工作卷。另用 `TestFailedArchiveCleanupGuards` 和 `TestFailedArchiveRetriesPinnedDeployment` 检查操作或实例不符、版本缺失、数据库拒绝确认、删除中断和同名实例被替换。定向用例通过 `-race`。未连接真实集群，未启用 Redis，共享模式用例未运行。
