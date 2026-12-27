# 2026-12-27 验证接管缺段和订阅收尾

- 日期为 2026-12-27。
- 范围为 `plugins/conversation/queue/deltas_test.go` 和 `plugins/conversation/queue/delta_journal_test.go`。
- 新增测试让队列在旧租约退出、引用缺失、缓存短读、提交回执丢失和终态压缩时重放原始分片。分别检查轮内位置、WebSocket 序号、读写范围、控制帧顺序和订阅关闭时机。
- 同一轮的文件事件和接管记录会占用 WebSocket 序号。仅核对最终文本无法发现越过缺口、重复交付或提前结束订阅的问题。
- 使用独立 PostgreSQL 和可注入故障的临时增量存储运行 `go test -race -count=1 -run '^TestDelta' ./plugins/conversation/queue`。结合本机专用 Redis 上的 Session 用例，按仓库模块归属和覆盖门槛核对 `turnqueue`。原有数据库夹具的 PostgreSQL 适配仅用于本地复验。
