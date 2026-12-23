# 会话、消息与队列

[Conversation](plugin.yaml) 保存会话记录、消息、轮次请求和回执。所有构建配置都包含它。用户在发送后断线时，服务可以按原请求 ID 查询接收结果，执行节点也可据持久化状态恢复待处理任务。

[Register](plugin.go) 在基础服务阶段接收上下文、并发上限 `Inputs.MaxConcurrentTurns`、Storage 和可选的 Redis 通知能力。`Outputs` 提供队列、会话记录、消息通知、报表和引用索引。Artifact 通过 `conversation.lock-session` 获取会话锁。数据库连接的生命周期由 Storage 管理。

## 从请求到恢复

1. [New](service.go) 从 Storage 取得数据库，按 `cfg.Engine.MaxConcurrentTurns` 打开待处理队列，创建记录和通知服务。
2. [队列](queue/MODULE.md) 维护请求回执、执行租约与事件游标。[Agent Loop](../agent-loop/README.md) 取得执行权后才向运行中的 Agent 派发任务。
3. [记录模块](records/MODULE.md) 负责消息和历史数据。[通知模块](notification/MODULE.md) 负责用户通知，和节点之间的队列唤醒分开处理。

## 可选依赖与工具

队列只依赖 [Wakeups](queue/wake.go) 中的 `Notify` 和 `Watch`。[Inputs.Wakeups](plugin.go) 用 `cap:"queue.wakeups" optional:"true"` 声明可选依赖。若产品包括 [Redis](../redis/README.md)，生成器将其 `Outputs.Wakeups` 填入 `Inputs.Wakeups`。未编入时传 `nil`，队列仍可轮询。此时显式设置 `GRASP_REDIS_URL` 会使启动失败。

[tools.Bind](tools/tools.go) 提供 `ask_question`、`ask_form` 和 `get_history`。若历史记录存在但工具不可见，请同时检查 [MCP](../mcp/README.md) 的会话授权。

## 验证

在仓库根目录验证轮次被接管后，原执行者无法覆盖新的队列状态。默认使用 SQLite，其他数据库需要对应的测试连接。

```bash
go test ./plugins/conversation/queue -run '^TestExecutionFencing$' -count=1
```
