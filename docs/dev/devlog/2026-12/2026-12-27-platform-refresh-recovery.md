# 2026-12-27 平台工具连接刷新失败后仍能确认原轮次结果

- 日期：2026-12-27
- 范围：`sandbox-gateway/sandbox/internal/service`、`plugins/sandbox/gateway`、`docs/content/{,en/}help/grasp-tool.md`、`CHANGELOG.md`
- 做了什么：刷新已用过的平台连接时，Worker 在取出队首和启用工具授权前，用保存的原生会话参数重试一次握手。再次失败时，仅对仍能从队列移除的操作关闭接收，观察端沿用 `TurnRetired` 回执。后续排队消息保留独立的启动机会。重连时恢复原生会话，下一轮重新发现工具，避免使用旧授权期间打开的连接。
- 为什么：[复审记录](https://github.com/cocofhu/grasp/pull/1948#issuecomment-8120636584) 指出第二轮握手失败后，已接收记录和实际队列不一致。在 `2c40c6239c` 的本地包上复现，正式操作号的 `turn/start` 和随后仅接回原操作的 `turn/observe` 都返回 `ErrResumePending`。两次进程启动仅产生一次模型输入和一次历史调用。
- 如何验证：Linux 独立回环网络、Go 1.26.12、PostgreSQL 14.25，使用合成授权和历史响应。重建 Runner 包，使用正式 Gateway 客户端、Runner、Worker、stdio 和 MCP 处理程序。故障注入使用 Codex app-server 协议替身，在第二轮握手前退出。本次未用真实厂商客户端注入故障，未连接厂商服务。

| 场景 | 观察结果 |
| --- | --- |
| 握手失败一次 | 原轮次完成，epoch 2 和 3 接回同一操作。共启动 3 次、输入 2 次、历史调用 2 次。Worker 和原生会话不变。 |
| 握手连续失败两次 | 启动返回 `ErrResumePending`，两次观察均返回 `ErrTurnNotAdmitted`。这一轮没有输入和工具调用。重开同一 Chat 后下一轮可沿用原生会话和自己的授权。 |
| 队首后已有消息 | 覆盖重试成功和队首退役两条路径。核对绑定及释放次序，已执行的轮次仍可观察，队尾各执行一次。 |

在仓库根目录用本地测试包复查，`TEST_POSTGRES_DSN` 指向隔离的临时 PostgreSQL。

```sh
export GRASP_TEST_DRIVER=postgres GRASP_TEST_DATABASE="$TEST_POSTGRES_DSN"
rt="$(mktemp -d)"
./scripts/build-sandbox-runtime.sh "$rt"
export GRASP_RUNTIME_BUNDLE="$rt/sandbox-runtime.tgz"
go test -race -count=3 ./plugins/sandbox/gateway -run '^TestPlatformStdio(RefreshFailure|RoundTrip|Exit)$'
(cd sandbox-gateway/sandbox && go test -race -p 1 -count=1 ./internal/service ./internal/projectchat ./internal/daemon)
go test -race -p 1 -count=1 ./plugins/conversation/queue ./plugins/agent-loop/execution/session -run '^TestPlatform(AccessPostgres.*|RenewalAndRetirementPostgres)$'
```
