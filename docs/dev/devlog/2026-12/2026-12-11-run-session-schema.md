# 2026-12-11（持久化运行与会话的关联）

- 日期：2026-12-11
- 范围：`server/internal/models`、`server/internal/solo/internal/store`、`server/internal/database`、`server/internal/handlers`
- 做了什么：添加 `runs.session_id`、`runs.execution_version` 和 `solo_sessions.run_id`。旧运行默认使用旧执行器。工作流会话由数据库保证每个 Run 只关联一条，个人 Solo 保留空关联。个人会话列表按关联过滤。
- 为什么：会话适配器要在进程重启后按 RunID 查回原会话。先提供可以单独审核的数据库约束，再接入幂等创建和运行入口。
- 如何验证：`TestSchemaSnapshot` 和 `TestStartRunTransaction` 覆盖 SQLite、MySQL 8.4 与 PostgreSQL 16。启动事务的 SQL 快照仅更新 Run 插入的两个字段和参数。`TestWorkflowSessionStorage` 覆盖旧执行版本默认值、每个 Run 唯一会话和个人 Solo 列表过滤。合入需要维护者添加 `schema-change`。
