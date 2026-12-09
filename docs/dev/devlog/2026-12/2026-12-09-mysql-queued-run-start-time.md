# 2026-12-09 MySQL 严格模式下可以创建排队 Run

- 日期：2026-12-09
- 范围：`server/internal/models/priority.go`、`server/internal/engine/start_run_dialect_test.go`。
- 做了什么：`Run.BeforeCreate` 在 MySQL 上遇到还没有开始时间的 Run 时，插入语句不写 `started_at`，由数据库存 NULL。读出时仍是零值时间，接口返回不变。SQLite 和 PostgreSQL 继续写入原来的零值，存储内容和排序都不变。
- 为什么：排队 Run 的 `StartedAt` 是 Go 零值，MySQL 驱动把它写成 `0000-00-00`，MySQL 8.4 默认的严格模式拒绝这个值（错误 1292），工作流无法启动。`runs.started_at` 本来允许 NULL，不需要改表结构。MySQL 的 NULL 与 `0000-00-00` 在排序中都排在最低，列表顺序不变。只改 MySQL，是因为 PostgreSQL 降序时 NULL 排在最前，会改变排队中被取消的 Run 的位置。 [#1589](https://github.com/cocofhu/grasp/issues/1589)
- 如何验证：新增三库用例 `TestStartRunQueuesOnEveryDialect`，修复前在 MySQL 8.4 默认模式下复现 1292，修复后三库都能创建排队 Run 和变量、更新工作流的 `last_run_at`，并核对只有 MySQL 存 NULL。带 MySQL 8.4 与 PostgreSQL 16 的 `go test ./...`、`go vet`、`golangci-lint` 通过，三库模式快照不变。
