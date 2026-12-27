# 2026-12-27（接管已完成回答时核对只读回执）

- 日期　2026-12-27
- 范围　`plugins/sandbox/gateway/sandboxtest`、`plugins/agent-loop/execution/session/turn_storage_test.go`
- 做了什么　#1857 的 ACP 测试端按 Chat 记录原操作的 Worker 代次、租约和 `prompt_done` 序号。新持有者通过 `final=1` 只读连接核对同一结果。测试端发出 `turn/confirm`，核对 `turn/ack` 的回答 ID 和完成位置后返回 `turn/released`。观察连接不派发提示词。
- 为什么　原执行者已保存待写入的回答，接管者没有启动时的连接。测试端缺少观察入口，导致接管者在提交后持续重试握手，两个执行者无法按期退出。
- 如何验证　在独立 PostgreSQL、Redis 和本地测试 S3 环境运行 `TestTakeoverRetriesOnlyCompletedReply`。旧数据库夹具用工作树外的 Go overlay 切换到 PostgreSQL。保留写入失败注入和原 8 秒等待，检查两个队列退出、一次调用、一问一答，以及第 2 个租约按原第 3 帧确认一次。`TestACPFinalObservationIsReadOnly` 检查错误身份、位置和第二次提示词均不能取得释放回执。
