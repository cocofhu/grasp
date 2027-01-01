# 2027-01-01 兼容数据库的滚动发布与回合并发热更新

- 日期为 2027-01-01。
- 范围包括 `cmd/gen-plugins`、`profiles`、`cmd/grasp`、`internal/buildmanifest`、`plugins/storage/database` 和 `plugins/conversation/queue`。
- 将构建的功能清单摘要与安装的数据标识分开。兼容安装沿用原记录，仍校验租户和实际结构。回合认领读取当前配置，保留租户锁和执行租约。
- 新增路由不应导致数据迁移。调整并发也无需停止所有进程或改写数据库。
- 验证覆盖 SQLite、MySQL 8.4 和 PostgreSQL 16 的结构快照、租户隔离和并发认领。用 `56c28e3` 初始化 PostgreSQL，依次用新旧版本打开同一安装，核对安装和锁行版本不变。通过挂载文件原子替换、队列和配置的竞态测试。发布演练使用真实 PostgreSQL 和模拟的 Kubernetes 与 Apollo 接口。
