# Token 用量账本、统计与计价

[Usage](plugin.yaml) 是所有产品的必需插件，独占 [用量事件和报告收据](schema/schema.go) 两张表。实时执行和断线恢复都需要结算同一次操作，漏掉任一入口会让已完成的调用少计用量。[用量路由](routes/routes.go) 提供统计、明细和模型价格，账户认证由 [Identity](../identity/README.md) 处理。

获准访问项目共享会话的成员在沙箱详情中可同时查看本会话累计用量和项目内保留的共享会话合计。合计沿用同一份计量回执和定价规则，排除私聊，按操作号去重。项目或会话删除后，已记账用量继续留在平台账本中。

## 写入和启动

[Register](plugin.go) 从 Storage 取得数据库和按安装隔离的 `storage.usage` 桶。它在服务装配期间启动一个[记录器](internal/app/recorder.go)，先重放已有报告，再将同一个 [Reporter](api/usageinput/report.go) 交给 Sandbox 和 Agent Loop。关闭或启动回滚时，`env.OnStop` 在数据库关闭前停止重试。无需额外配置。

每份报告先尝试写入 S3 的 `usage/reports/`，随后尝试在一个 SQL 事务内提交收据和事件。来源、会话 ID 和操作 ID 决定收据，重复投递不会重复结算已完成的调用。数据库提交失败时，已写入的对象可供定时重试和重启恢复。两处均不可用时只能在当前进程内保留报告。详见[账本约束](MODULE.md)。

安装信息和会话报表通过[查询接口](api/queries/reader.go)读取用量。需要一致快照的调用方传入已有事务。

## 查询与计价

登录用户可读取 [统计、明细和价格表](openapi/paths/tokenledger.yaml)。管理员通过 `PUT /api/stats/token/pricing` 替换整张价格表。路由装配时，Usage 提供账本读接口，Identity 提供[价格设置和未知模型别名](../identity/installation/api/pricing/settings.go)。Usage 校验价格，以每百万 Token 为单位，分别计算输入、输出、缓存读写费用。改价后，历史用量按新表估算，未定价用量仍计入总量。

[统计和明细](api/stats/token_ledger_rows.go) 共用模型筛选和计价规则。[会话用量](api/stats/conversation_task_info.go) 在 Agent Loop 校验归属后使用同一份价格表。[平台状态](../conversation/platformstatus/MODULE.md) 由 Conversation 单独读取。

## 验证

在仓库根目录运行以下命令。第二项从空库启动，在对象写入后、收据插入前中断子进程。第一次重启补记报告，第二次重启重放同一对象并核对收据数、事件 ID 和用量。

```bash
go test ./plugins/usage/... -count=1
go test ./cmd/grasp -run '^TestCompiledUsageReplay$' -count=1 -v
go test ./plugins/http/handlers -run 'TestUsageStatsAcrossLocalMidnight|TestPlatformStatusIndependentOfReporting' -count=1
```
