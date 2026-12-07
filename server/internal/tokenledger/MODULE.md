# Token 账本

上下文：平台通用。

职责：持久化 Agent 实际操作的用量报告，保存事件和回执，为报表、Solo 与工作区提供查询。

拥有的表：`token_usage_events`、`token_usage_reports`。表定义在 `internal/store`，组合根使用 [`schema.Tables`](schema/schema.go) 按原顺序登记。

对外接口：[Writer、Reader 和 ThreadReader](api/ledger.go)，以及[用量输入](api/usage.go)。组合根用 [`Module`](module.go) 装配写侧并管理 journal。现有读取入口通过 [`ReaderFor` 和 `ThreadReaderFor`](reader.go) 绑定数据库或调用者的事务。

依赖：写入时由组合根提供[运行归属查询](api/attribution.go)。报表和 Solo 负责定价、时间窗口、分页输出和接口响应。账本接口提供事件、用量合计和回执状态。

不变量：先持久化 journal，再在同一事务内提交回执与事件。回放用同一操作 ID 去重，已完成的报告保持稳定。未测量与已报告零保留各自的语义。运行和工作流名称是写入时快照。Solo 查询使用调用方已有的只读事务。

进程内状态：每个数据库绑定一个 recorder，重试循环处理未提交报告及存储故障时保留的内存副本。组合根在应用退出时停止它。

测试：在 `server/` 运行 `go test ./internal/tokenledger/...`。内存 fake 和真实 SQLite 共用契约测试，另外验证旧 journal 回放与数据库故障恢复。
