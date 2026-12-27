# 2026-12-27 接管队首时核对原 Worker 的启动回执

- 日期为 2026-12-27。
- 范围包括 `plugins/agent-loop/execution`、`plugins/sandbox/{gateway,manager}`、`sandbox-gateway/link` 和 `sandbox-gateway/sandbox`。
- Server 用已保存的消息号派生稳定操作号，把准备好的 Worker 代次写进原队首检查点。R3 的单跳派发、Runner 的签名请求和 Worker 回执都核对同一个号。受管会话从独立的 Turn 流启动，保留本机厂商协议和会话准备。
- 开流成功后仍可能丢失启动回执。接管时只观察原操作。原 Worker 可在入队锁内确认接纳或拒绝迟到的启动。另一个进程的空记录无法证明之前没有执行。
- 复验可运行 `go test -C sandbox-gateway/link ./...`、`go test -C sandbox-gateway/sandbox ./internal/daemon ./internal/handler ./internal/service` 和 `go test ./plugins/sandbox/gateway/acp`。`TestTurnLostReceiptCountsNativeAndTool` 用本地 CLI 替身调用独立追加工具，丢弃首个回执，切换到空白进程代次，再接回原操作并重复投递。原生命令和工具均只执行一次。`TestTurnReceiptHoldsHeadAcrossReplacement` 核对不同进程的拒绝和无效回执均不能放行队首。
- 隔离联调使用临时 PostgreSQL、Redis 和两个 Server 进程。Runner 只连 Gateway A，从 B 派发。在 X1 工具落盘后屏蔽首次启动回执并阻塞工具退出，停止持有租约的测试进程。租约到期后由另一进程接管，分别观察原 Worker 和先切换空白 Worker 再恢复原路由。两组各一个执行方，X1 启动请求、厂商替身启动和工具追加各一次。X2 等 X1 结束，同项目 Y1 在 X1 阻塞期间完成。未访问真实厂商，未模拟原进程永久消失后的产品处置。
