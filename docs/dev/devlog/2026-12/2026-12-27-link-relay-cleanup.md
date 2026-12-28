# 2026-12-27 双向流中断后释放两端的复制任务

- 日期为 2026-12-27。
- 范围为 `sandbox-gateway/link` 的 `Relay` 及内存单元测试，关联 #1873。
- 原实现只判断先结束的复制方向是否出错。先正常收到 EOF、随后反向写失败时，后一个错误会被忽略。普通关闭只会向 yamux 对端发送 FIN，等待发送窗口的写入可能继续阻塞。
- 将双向复制移到独立文件。正常 EOF 只结束目标写方向。任一方向复制失败、半关闭失败或调用方取消时，先重置支持该操作的流，再关闭这对端点，等两个复制任务退出。保留用途和连接代次校验。
- 用 `net.Pipe` 承载两条内存流，固定测试窗口并交付超过窗口一字节的数据。修改前关闭慢流后，对端复制任务在两秒内未返回。修改后验证两端窗口释放通知、写入端退出和相邻流前后各 32 × 8 KiB 的逐字节回显，最后确认底层会话仍打开且流数归零。也检查正常半关闭、恢复读取、读写错误和取消。
- 在内存中用同一套开流和转发逻辑验证七种服务。六种固定服务拒绝指定端口，应用服务分别验证 5173、6089、6100 可用和 6090、6095、6099 被保留。逐项核对开流参数、读超时后恢复、请求半关闭后读完响应、写满窗口后超时及接收端中止。服务清理函数须执行，两端流数须归零，底层会话保持打开。
- 在 `sandbox-gateway/link` 下运行 `go test -race -count=1 ./...` 和 `go vet ./...` 通过。运行 `go test -race -count=100 -shuffle=on -run '^Test(ServiceStreamsInMemory|Relay(DrainsAfterEOF|Interrupt|SlowStream|WithoutHalfClose)|ServiceScope|AllocationBinding|HeartbeatLeavesTimeToRefreshWriteDeadline)$' .` 通过。未做外部连接及跨副本集成验收。
