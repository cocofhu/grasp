# 2026-12-27 停止回复只作用于原轮次

- 日期为 2026-12-27。范围包括 `plugins/agent-loop/execution`、`plugins/conversation/queue`、`plugins/http/handlers`、`plugins/conversation/web` 和会话 OpenAPI。
- A 的停止回执可能在换副本时丢失。按会话重试会误停已经执行的 B，也会移除等待的 C。外部操作核对后选择继续也能触发相同问题。
- HTTP 和 WebSocket 都传原 `turnId` 与 `controlId`。服务每次复核权限。队列编辑行保存原决定，按租户、会话和控制号去重。Worker 检查轮次、认领与期限，沿该轮上下文把操作号交给 ACP。普通停止保留队尾，单条撤回、关闭会话和人工决定丢弃冻结队列各自独立。回执不占用续传序号。
- 在隔离的 PostgreSQL 和 Redis 上设置 `TEST_POSTGRES_DSN` 与 `TEST_REDIS_ADDR`。运行 `go test -race -count=1 -v ./plugins/http/handlers ./plugins/agent-loop/execution/session -run '^Test(PostgresCancel.*|ExternalActionReviewPostgres)$'`，测试使用本地 S3 和 Worker 替身。核对两条入口、双副本和并发重试，检查原消息号、状态、启动顺序和调用次数。外部操作只发出和核对各一次。继续后只有明确停止 B 才产生一次原生取消，C 仍执行。
- 在 `web/` 运行 `npm test -- ../plugins/conversation/web/lib/conversation/turnCancellation.test.ts ../plugins/conversation/web/lib/conversation/useConversationChat.test.ts`，检查换入口、切换会话与下一轮开始后的重试。
