# 2026-12-08（凭据移除工作单元）

- 日期为 2026-12-08。
- 范围包括 `server/internal/database`、`credential`、`modelconfig`、`lifecycle`、凭据接线和 `server/modules.json`。
- 将模型连接清理和凭据删除移入 Lifecycle 的同一个工作单元，在两张表各自的所有者端口中执行原 SQL。保留凭据校验、清理条件、SQL 顺序、错误和提交后的 Codex 通知。
- 通过 `database.Handle` 让参与方使用同一个事务，实现 #1474 第 4 项的所有权边界。
- 以 SQLite、MySQL、PostgreSQL 上的最终删除失败表征和嵌套保存点测试验证原子性，以原 HTTP 表征、三种数据库模式快照和注册顺序核对验证接线。
