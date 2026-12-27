# 2026-12-27 平台按轮授权的独立单元测试

- 日期为 2026-12-27。
- 范围为 `plugins/conversation/queue` 和 `plugins/mcp/host`。

`scripts/cover-check-server.sh` 单独运行核心包，不包含会话服务，也不设置 PostgreSQL DSN。原先只有会话集成测试能覆盖的签发、在途复核与回收路径需要独立的回归测试。

队列从同一次 `database.Handle.For(ctx)` 取得连接与安装标识。单元测试使用 PostgreSQL 方言、内存 SQL 替身和临时载荷文件，校验队首与执行记录的锁定顺序、检查点、持久化参数和事务结果。写入失败、更新零行或提交失败都不得返回凭据。测试还覆盖续租、权限收窄、撤销后的延迟写入以及队首退出时清理绑定。

MCP 测试核对工具收到的原操作上下文，在 HTTP 准入和枚举之间撤销授权，并通过虚拟时间验证流在撤销后停止心跳。会话仍存活时保留会话标识，待会话结束再释放。

未设置数据库 DSN 时运行以下单元测试。最后两组 PostgreSQL 集成用例仍负责验证真实行值、回滚、租约与并发行为。

```sh
go test -race -count=1 ./plugins/conversation/queue -run '^TestPlatform(Grant|AccessRequiresAnOperationOwner|Operation.*|Bind.*|Issuance.*|Lease.*|Retirement.*)$'
go test -race -count=1 ./plugins/mcp/host/...
```

在独立的本地 PostgreSQL 上设置 `TEST_POSTGRES_DSN` 后运行以下命令。

```sh
go test -race -count=1 ./plugins/conversation/queue ./plugins/agent-loop/execution/session -run '^TestPlatform(AccessPostgres.*|RenewalAndRetirementPostgres)$'
```
