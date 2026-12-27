# 2026-12-27（断线后按原 Worker 和已保存的回答收敛轮次）

- 日期：2026-12-27
- 范围：`plugins/agent-loop/execution`、`plugins/conversation/queue`、`plugins/sandbox`、`sandbox-gateway/{link,gateway,sandbox}`、中英文存储帮助和协议文档。
- 做了什么：派发时保存 Chat、沙箱启动绑定、Runner 启动号和 Worker 实例。观察请求沿用原操作号、租约代次和连续游标。Runner 验签并确认对应 Chat 没有正在换绑后，才能证明原进程缺失或被替换。只在原 Worker 上恢复观察，不重新发起工具。已保存的终态优先，缺少完整终态的计算明确中断。未知外部操作沿用按调用号查回执和按 Chat 等待决定的流程。
- 为什么：#1861 的三组对照表明，Gateway 重连不代表原进程仍在，单独的错误状态也不能证明它已退出。尤其是回答和用量已提交、Worker 收到 ACK 但没回 `released` 的窗口，重复生成和永久占用队首都会损害下一轮。连续失败达到原租约窗口后，观察者交还本地租约，保留原派发记录和后续队列供接管。超时本身不触发取消、重发或放行。
- 如何验证：在 Linux 上使用独立 PostgreSQL 16、Redis 7 和测试 S3。先按下方命令构建 Server 测试程序与原生 Runner。两个 Gateway 各自有注册表和连接池，均指向同一测试数据库和 Redis。合成 CLI 调用独立的模型与工具程序，工具向文件追加记录，无幂等去重。A 已写入第一条工具记录并阻塞后，排入 B，再注入故障。用 pidfd 核对原 Worker，结合进程代次、操作号、历史和队列判定结果。每组实测 3 次，以下为每次结果。

| 故障 | 原 Worker | Runner 启动号 | A / B | 提示词 / 模型 / 工具次数（两轮合计） | 剩余队列 |
| --- | --- | --- | --- | --- | --- |
| 断开 Gateway 注册连接并切换副本 | 存活 | 不变 | ok / ok | 2 / 2 / 2 | 0 |
| SIGKILL 原 Worker | 退出 | 不变 | stopped / ok | 2 / 2 / 2 | 0 |
| SIGKILL Runner，在同一沙箱身份下重启 | 退出 | 改变 | stopped / ok | 2 / 2 / 2 | 0 |

用 `TEST_POSTGRES_DSN` 和 `TEST_REDIS_URL` 指向专用测试服务，确保 `moto_server` 在 PATH 中。从仓库根目录运行以下命令。

```bash
out="$(mktemp -d)"
go test -race -c -o "$out/session.test" ./plugins/agent-loop/execution/session
go build -C sandbox-gateway/sandbox -o "$out/runner" ./cmd/backend
TEST_TURN_SERVER="$out/session.test" TEST_TURN_RUNNER="$out/runner" \
  go test -C sandbox-gateway/gateway -race -count=3 -v -run '^TestTurnProcessHandoff$' ./internal/service
go test -race -count=1 -v -run '^Test(WorkerLossPostgres|FinalDeliveryPostgres|FinalReceiptKeepsReviewPostgres|ObservationWindowStartsOnDisconnect|UnreachableObserverYieldsWithoutAdvancing)$' \
  ./plugins/agent-loop/execution/session ./plugins/conversation/queue
rm -- "$out/session.test" "$out/runner"
rmdir "$out"
```

双副本回归用回环 Worker 替身控制最后一次 ACK。A 的第 2 帧和回答已保存，B 排队，副本接管后仅允许 `final=1&after=2` 核对。503、404、409 和错游标证明均保持队首。确认缺失、替换或 Runner 重启后，历史共四条，A 的原回答和 17 + 5 token 账目各一份，B 完成。另一组外部发送一次，按调用号查询一次，结果仍未知。两个副本刷新后 B、C 仍按原顺序暂停，选择取消后无新增启动。

Gateway 故障覆盖注册连接断开和副本切换，没有终止整个 Gateway 宿主。故障注入不调用供应商模型或真实外部业务。
