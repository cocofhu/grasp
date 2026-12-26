# 2026-12-26 Gateway 确认首次创建中断前的资源写入（#1810）

- 日期为 2026-12-26。
- 范围包括 `sandbox-gateway/gateway/internal/{service,driver}`、`sandbox-gateway/RUNNER.md` 和 `CHANGELOG.md`。
- 首次创建与冷恢复共用 `CreateTracked`。Gateway 在每次写入前把操作 ID、目标资源和条件更新所需的 UID 一起存入 PostgreSQL。接手副本确认最后一步是本次操作的 Secret 或 PVC 后，立即报告首次创建中断，保留身份信息供删除使用。已记录 Deployment 请求时，仍核对就绪状态和 Runtime 绑定。
- 过去只有写入超时返回后才会记录前置资源，进程中断可能丢失这一步。即使记录存在，首次创建也只检查 Deployment。首次创建没有可恢复的归档，只有冷恢复保留原有的启动重试提示。
- 在临时 PostgreSQL 16 和 Kubernetes fake client 上运行 `TestInitialPrerequisiteConfirmation`。分别模拟超时迟到、写入后退出和退出后才写入，让新服务通过独立连接池接手。修复前 Secret 和 PVC 的 6 个用例失败，修复后 9 个用例全部通过，包括拒绝错误操作、认领就绪 Deployment 和删除后无残留。未连接真实集群。
- 首轮复审发现单实例在受理后、首个检查点前查询 `/status` 会得到 `not_found`。此时尚未发送 Deployment。进程内的首次创建标记让该阶段返回 `pending`，驱动返回后即清除标记，保留就绪和恢复探测。操作 ID 和实际目标仍在同一检查点落库。
- `TestInitialCreateStatusBeforeCheckpoint` 用通道暂停驱动，在 PostgreSQL 中确认记录为 `creating` 且尚无操作 ID。修复前查询得到 `not_found`，修复后得到 `pending`，放行后为 `running`。首次创建中断用例还核对 `SandboxService.Status` 返回 `error`。
