# 2026-12-27 原轮取消与最终回答确认的组合回归

- 日期为 2026-12-27。范围为 `plugins/agent-loop/execution/session/queue.go` 和同目录的 `cancel_review_postgres_test.go`。
- 同步已合入最终回答确认的 release，保留 `HasFinalReply` 和接管时的 `ConfirmOnly`。运行中的取消仍由原轮上下文交给 ACP，不额外发送按会话取消。
- 人工核对后继续执行 B、C 时，测试 Worker 原先只读取取消消息。服务端等待释放，Worker 等待断开，队首无法前进。现在读协程把最终 ACK 交还给写协程。写协程发出位置 2 的 `prompt_done` 后，核对原操作、会话、代次、租约、回复和位置，再发出 `released`。
- 在隔离 PostgreSQL、Redis 和测试 S3 上用 `-race` 复验 `TestPostgresCancelAfterReview`、`TestFinalDeliveryPostgres` 和 `TestFinalReceiptKeepsReviewPostgres`。正常结束 B 和明确停止 B 两条路径都要求 B、C 按序各释放一次，原生取消次数分别为 0 和 1。用 `./scripts/cover-check-server.sh 90` 核对核心覆盖率。
