# 2026-12-22（离线轮换的数据库前置条件）

- `cmd/grasp/rotation_test.go` 用运行产品的 `serverschema.New()` 创建待轮换的数据库，避免测试把源码仓库的全表快照当成精简安装数据库。保持命令入口对当前产品结构的严格校验。
- full、minimal 分别在 SQLite、MySQL 和 PostgreSQL 执行 `TestOfflineKeyRotation`，包括坏记录、审计失败与成功轮换，六组均通过。
