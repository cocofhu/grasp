# 2026-12-27 E2B 双 Gateway 接管与全新安装

- 日期为 2026-12-27。
- 范围包括 `compose.e2b.yaml`、`sandbox-gateway/deploy/e2b`、Gateway 的 E2B 驱动和恢复服务、Runner 启动脚本与 SSH 回归。
- 为同池两个 Gateway 配置独立监听和私有转发地址。在 PostgreSQL 中先记录原生 Connect 意图，将取回的凭据和运行阶段一次提交。独立快照绑定源实例、快照和目标 Runner 代次。停止系统 SSH 后再准备特权分离目录。
- 提供方可能在应答送达前完成操作。仅看到实例运行，无法证明私有代理仍接受旧凭据。构建中的已知快照也不能重复提交。
- 使用独立 PostgreSQL、Redis 和 HTTP 提供方替身运行 `TestNativeTakeoverAfterLostReplies` 与 `TestLateSnapshotAndRestoreAcrossReplicas`。两项均通过。离线模板和 Compose 测试、OpenSSH 策略测试通过。未调用真实 E2B 或 AGS。
