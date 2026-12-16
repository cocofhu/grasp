# 2026-12-16 准备发布 Grasp 5.2.0

- 2026-12-16 将 `CHANGELOG.md` 的待发布内容归入 5.2.0，并将升级警告放在版本说明开头。
- `.env.example`、`compose.release.yaml`、`start.sh`、`sandbox-gateway/deploy`、网关配置测试和 `.github/workflows/release-smoke.yml` 统一使用 5.2.0 镜像。同步更新中英文 README、Docker 部署指南和 `CONTRIBUTING.md`。
- 工作流改用共享会话。首次启动会取消旧引擎未完成的运行并移除六张旧表，因此部署前要停止旧实例，备份并验证数据库和文件可以一起恢复。保留旧镜像摘要以便回滚。
- 验证版本时，核对 Compose 展开的三个镜像和 Kubernetes 配置，运行网关、服务端、前端、迁移和文档测试。发布镜像后用 `release-smoke` 按摘要验证空库安装、首位管理员创建和示例任务。
