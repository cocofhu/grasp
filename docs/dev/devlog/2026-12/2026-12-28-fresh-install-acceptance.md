# 2026-12-28（V6 全新安装验收与 Gateway 连接边界）

- 日期：2026-12-28
- 范围：`docs/dev/fresh-install-acceptance.md`、`docs/content/guide/architecture.md` 及其英文页、`sandbox-gateway/deploy/docker/README.md`、`sandbox-gateway/GATEWAY.md`、`sandbox-gateway/gateway/docs/API.md`。
- 做了什么：为 [#1883](https://github.com/cocofhu/grasp/issues/1883) 记录[验收矩阵](../../fresh-install-acceptance.md)，分列本地核验、#1967 作业和维护者的 MiniInfra 实测。同步 8080 与 8094 的访问范围、Kubernetes 登记入口、Browser 流和九种服务的编号与用途。
- 为什么：合入后的工具和路由清单已不同于 H11。验收需要按同一文件树复查，区分空库启动、裁剪检查、原生 CLI 与替身，并明确未测环境。
- 如何验证：核对合入点、PR 提交与试合提交的 Git 树和原始作业日志。重新生成 13 组清单，对照依赖、工具、路由和表定义。临时 PostgreSQL、Redis 与 SQLite 测试库覆盖快照、回执及转发，Gateway 覆盖率 90.0%。生成检查、定向竞态、预览与桌面测试、文档资源测试、836 页轻量构建和审计通过。MySQL 与全栈启动复用上游日志，未重做双池和服务器故障演练。
