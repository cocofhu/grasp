# 2026-12-09 Run 创建改由 Engine 工作单元承载

- 日期：2026-12-09
- 范围：`server/internal/engine/start_run.go`、`server/internal/engine/engine.go`、`server/internal/workflow/{api/last_run.go,module.go,internal/store/catalog.go,MODULE.md}`、`server/modules.json`、`server/internal/engine/start_run_transaction_test.go` 及 `testdata/start_run_sql/`。
- 做了什么：Run 创建事务抽成 `Engine.createQueuedRun`，登记到 `modules.json` 的 `unitsOfWork`。事务内仍依次写 Run、各个变量，再更新工作流的 `last_run_at`。工作流更新改走 `workflow/api.LastRunRecorder`，用 `database.WithTx` 把事务放进 ctx，Workflow 存储通过 `Handle.For(ctx)` 加入，不再接收 `*gorm.DB`。
- 为什么：#1474 第 7 项此前因 MySQL 严格模式无法创建 Run（#1589）而跳过。原来 Engine 通过自己声明的接口把事务交给 Workflow，archguard 的事务检查把这次调用算作同模块调用，没有统计到 Workflow。改为嵌入 Workflow `api` 中的接口后，守卫在登记前报告“transaction involves run, workflow”，登记后通过。Run 与变量仍由 Engine 直接写入，对应的表归属例外保持原样，由 #1649 第 3.5 节处理。 [#1474](https://github.com/cocofhu/grasp/issues/1474)
- 如何验证：重构前在 SQLite、MySQL 8.4、PostgreSQL 16 上记录事务内三类语句的 SQL 模板作为金标准，重构后逐字一致；三库都核对所有写入在同一个事务连接上，最后一步失败时 Run、变量和工作流更新全部回滚。archguard 事务例外保持 0，带 MySQL 与 PostgreSQL 的 `go test ./...`、`go vet`、`golangci-lint` 通过。
