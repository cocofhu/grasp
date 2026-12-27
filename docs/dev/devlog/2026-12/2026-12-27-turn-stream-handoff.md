# 2026-12-27 在已打开的 Turn 流上核对 Runner 连接归属

- 日期为 2026-12-27。范围包括 `sandbox-gateway/link` 和 `sandbox-gateway/sandbox/internal/service` 的接回测试。
- Runner 在同一启动代次内换到另一 Gateway 后，Worker 和执行租约的代次都可以不变。旧流仍能发出迟到的首条提示词、取消或追加输入。
- Turn 沿用 Session 的连接归属检查。持有连接的 Gateway 在 `/api/turn/start`、`/api/turn/observe` 升级和每条客户端消息完成前检查原连接。已接纳的操作仍可在原 Worker 上按原号接回。
- 用 `go test -C sandbox-gateway/link -race -shuffle=on -count=20 -run '^Test(Turn.*|Session.*|ServiceStreamsInMemory|Relay.*)$' .` 复验完整与拆分输入、半关闭、写满窗口和单流重置。迟到首发经 Relay 被拒时，Worker 端只收到重置，同连接的另一条观察流仍可收完回复。用 `go test -C sandbox-gateway/sandbox -count=1 -run '^Test(ReattachReusesWorkerBinding|ReattachKeepsRunningOperation|TurnLostReceiptCountsNativeAndTool)$' ./internal/projectchat ./internal/service ./internal/handler` 核对原进程和工具次数。
- 本地联调用两个 TLS Gateway、独立 PostgreSQL 和 Redis，以同一个 Runner 身份先后在 A、B 通过 WSS 登记。旧连接仍能回应 Ping，两入口的新流都到达 B。接收替身在修正前收到 4 次迟到升级和 10 条迟到命令，修正后连续 3 轮均为 0。另用真实 Worker 处理器和本地 CLI 替身阻塞首轮完成，按原操作号和原执行代次接回，每轮原生启动和独立工具追加各 1 次。未连接真实厂商。
