# 2026-12-27 E2B 双 Gateway 接管与全新安装

- 日期为 2026-12-27。
- 范围包括 `compose.e2b.yaml`、`sandbox-gateway/deploy/e2b`、Gateway 的 E2B 驱动和恢复服务、Runner 启动脚本、SSH 回归和独立的 `scripts/e2b-recovery-smoke.py`。
- 为同池两个 Gateway 配置独立监听和私有转发地址。在 PostgreSQL 中先记录原生 Connect 意图，将取回的凭据和运行阶段一次提交。独立快照绑定源实例、快照和目标 Runner 代次。停止系统 SSH 后再准备特权分离目录。
- 提供方可能在应答送达前完成操作。仅看到实例运行，无法证明私有代理仍接受旧凭据。构建中的已知快照也不能重复提交。
- 明确拒绝的恢复请求没有生成实例，后续可以按新代次重试。回执不明的创建必须沿用已提交的代次，不能因暂时查不到结果就再次创建。
- 独立 PostgreSQL、Redis 和 HTTP 替身下的三项跨副本回归通过。离线模板和 Compose、OpenSSH 目录和策略测试通过。使用 Server、两个 Gateway、临时 S3 桶和 Docker guest 验证自动确认、手动唤醒和 Connect 回执丢失。三轮均通过真实 Runner 和 SSH 核对原文件、目录模式、绑定及回收。提供方接口为本地模拟，未调用真实 E2B 或 AGS。复现步骤见[故障演练](../../../../sandbox-gateway/deploy/e2b/recovery.md)。
