# 2026-12-27 按原 Worker 的连续游标恢复聊天输出

- 日期：2026-12-27
- 范围：`sandbox-gateway/{link,sandbox,gateway}`、`plugins/{sandbox/gateway,agent-loop/execution,conversation/queue,redis}`、`cmd/grasp/services_gen.go`、存储帮助和协议文档。
- 做了什么：Worker 按 Chat 和稳定操作号连续编号，每个原事件拥有一个 `turnSeq`。观察请求带上最后确认的位置。Server 在同一个排序器中处理回执和实时事件，按序发布，把正文暂存在 Redis。现有执行日志只写受管增量的引用，在租约接管时保留同轮游标。客户端继续沿用 WebSocket 订阅。
- 为什么：从零计数无法区分重复传输和连续两个相同的字。缺少原前缀时，重建回复还会丢字。现在恢复先用已确认的前缀重建本地回复、工具事件和用量，再观察原操作。部分帧和缺口后的事件都不能推进确认位置。
- 如何验证：以下测试使用专用 PostgreSQL 与 Redis。设置 `TEST_POSTGRES_DSN` 和 `TEST_REDIS_URL` 指向本机隔离实例。双 Gateway 测试需要 Linux、Python 3 和可执行的临时目录。可在仅启用回环的网络命名空间内使用 Unix 套接字复验。

```bash
set -eu
out=$(mktemp -d)
go test -race -count=1 -run '^TestDelta' ./plugins/redis
go test -race -count=1 ./plugins/sandbox/gateway/acp
go test -race -c -o "$out/session.test" ./plugins/agent-loop/execution/session
"$out/session.test" -test.v -test.run '^Test(ResumeRetriesWithSameOperation|TurnStreamOrderAndResume|TurnStreamTakeover)$'
go build -C sandbox-gateway/sandbox -race -o "$out/runner" ./cmd/backend
TEST_TURN_SERVER="$out/session.test" TEST_TURN_RUNNER="$out/runner" \
  go test -C sandbox-gateway/gateway -race -count=1 -v -run '^TestTurnStreamHandoff$' ./internal/service
```

在 PostgreSQL 14 和 Redis 6 上，重试用例覆盖开始记录、首个分片和中间分片的写入失败，以及输出前后断线。原订阅看到「甲」后，观察端只提供后缀。乱序和接管两例都在缺口前停在 3，补齐后到 6。双 Gateway 测试让首个「乙」的帧仅通过首字节，排空 A，等待同一 Runner 登记到 B。主 Chat 的原序号为 1 至 8，另一 Chat 为 1 至 5。主 Chat 启动和观察各一次，实时输出与最终历史均为「甲乙乙丙」。两个 Chat 的提示词、模型、工具次数分别都是 1。

双 Gateway 使用独立服务实例、注册表和数据库连接。分配驱动、本地 CLI、模型与计数工具是测试替身。没有使用真实账号、云资源或部署环境。Redis 最后写入后保留 24 小时，未验证容灾。终态确认和 UI 合流分别留给 #1857 和 #1858。
