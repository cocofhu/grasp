# 2026-12-27 在队列层复验原轮停止回执

- 日期为 2026-12-27。范围为 `plugins/conversation/queue/cancel_test.go` 和 `cancel_worker_test.go`。
- 核心覆盖率只统计选定包。HTTP 和 WebSocket 的交叉验证能发现误停，但没有把队列的回执读写和执行权检查纳入这项统计。
- 两个队列控制器在首次查找与提交之间交错写入，检查同一控制号只认第一次决定。分别让写入、准备阶段清理和确认失败，核对能否重试以及回执是否保留。用阻塞执行器检查 A 退出期间的两次停止只中断一次，B 升为队首后重放旧决定不会移除 C。另用待核对的队列区分普通停止、人工继续和明确丢弃。
- 运行 `go test -race -shuffle=on -count=3 ./plugins/conversation/queue -run '^TestCancelTurn'` 和 `./scripts/cover-check-server.sh 90`。本地用临时 Go overlay 将默认数据库夹具和触发器接到隔离 PostgreSQL，保留原断言、超时和包列表。
