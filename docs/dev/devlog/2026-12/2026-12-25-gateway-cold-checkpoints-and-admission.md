# 2026-12-25 Gateway 冷恢复接管、沙箱代理和预留去重

- 范围包括 `sandbox-gateway/gateway/internal/{api,driver,service,store}`、`sandbox-gateway/gateway/docs/API.md` 和 `sandbox-gateway/RUNNER.md`。
- 冷恢复只保存操作 ID 时，副本退出可能让接管方误等尚未创建的 Deployment。Gateway 现在会在 Secret 创建或更新、PVC 创建和 Deployment 创建前记录目标。条件更新还会保存原 UID。记录写入失败时停止派发，回读后只处理本次操作。
- E2B 和 AGS 在资源池校验中区分服务商域名和指定代理，并核对代理协议、主机和有效端口。使用旧标识的部署需排空原池，改用新池数据库。
- 受理创建和关闭预留共用 PostgreSQL 事务锁和存在性查询。同一安装的同一预留已有实例时返回 HTTP 409，避免重复创建和配额统计遗漏。
- 使用 PostgreSQL、Redis 和 client-go 模拟客户端，在四种写入已提交且回执尚未返回时中断工作线程，由另一副本接管。另测数据库拒写、回执丢失、命名空间变化、重复预留并发创建及 E2B 和 AGS 启动校验。验证范围包括 Gateway 竞态和覆盖率、Server 相关包、跨模块创建流程与 Docker 恢复。
