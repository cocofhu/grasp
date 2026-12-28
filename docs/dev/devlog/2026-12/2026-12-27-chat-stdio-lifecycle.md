# 2026-12-27 每个 Chat 的 stdio 连接随原轮次失效

- 日期：2026-12-27
- 范围：`sandbox-gateway/sandbox/internal/{projectchat,service}`、`plugins/sandbox/gateway`、`docs/content/{,en/}help/grasp-tool.md`、`CHANGELOG.md`
- 做了什么：沿用 #1945 的命令、进程身份、工具表和逐次调用授权。Runner 接受连接时记下当前 Worker 内的连接代次。开始读每帧时核对代次和进程归属，保留原轮次直到写回。撤销时淘汰整批连接，销毁 Worker 后拒绝迟到的开始请求。可恢复会话的常驻客户端在下一次有待处理消息时重启并恢复会话。单次运行的客户端沿用逐轮启动机制。对未实现的探测方法返回 JSON-RPC `-32601`。
- 为什么：在 [A1 双会话验证](https://github.com/cocofhu/grasp/issues/1864#issuecomment-8119261110) 之外，复现了仅做过发现的旧连接直到下一轮才发出首个完整请求，错误使用新授权。MCP 请求 ID 可以跨轮复用，不能凭它推断调用归属。旧连接失效后仍可在新连接上使用同一个 ID。
- 如何验证：在 Linux 仅启用回环网络，使用临时 HOME、合成凭据和模型响应。本地数据库选择 PostgreSQL 14.25。工具链为 Go 1.26.12、Node.js 24.24.0 和 Python 3。以下命令从仓库根目录执行，需预装对应客户端，`TEST_POSTGRES_DSN` 指向隔离的临时实例。

```sh
export GRASP_TEST_DRIVER=postgres GRASP_TEST_DATABASE="$TEST_POSTGRES_DSN"
rt="$(mktemp -d)"
./scripts/build-sandbox-runtime.sh "$rt"
export GRASP_RUNTIME_BUNDLE="$rt/sandbox-runtime.tgz"
(cd sandbox-gateway/sandbox && go test -race -p 1 -count=1 ./internal/projectchat ./internal/service ./internal/daemon)
go test -race -count=3 ./plugins/sandbox/gateway -run '^TestPlatformStdio(RoundTrip|Exit)$'
go test ./plugins/sandbox/manager ./plugins/sandbox/runtime -count=1 -run '^Test(PlatformStdioArchives|MCPServersJSONPlatformStdio)$'
go test -race -p 1 -count=1 ./plugins/conversation/queue ./plugins/agent-loop/execution/session -run '^TestPlatform(AccessPostgres.*|RenewalAndRetirementPostgres)$'
go test ./plugins/sandbox/gateway -count=1 -run '^TestPlatformAgentMatrixHistory$'
GRASP_PROJECT_E2E=1 go test ./plugins/sandbox/gateway -count=1 -run '^TestPlatformNative(Client)?History$'
```

## 并发、迟到与销毁

- 本地 Gateway、Runner、Worker、stdio 进程、MCP HTTP 处理和工具表走正式路径。双 Chat 使用 Codex app-server 协议替身、模拟授权和可阻塞的历史响应。A 与 B 使用相同请求 ID。A 等待时 B 能完成，A 断线接回后只执行一次。进入下一轮前验证原 Worker、CLI 和 stdio 均存活，切换后验证 Worker 保留、旧 CLI 和 stdio 退出。取消的响应直到新调用进入工具才返回。
- 分别主动关闭 A、强制结束 A 的 Worker、强制结束整个 Runner 并在原目录重启。用 Linux pidfd 观察旧进程退出。前两种情况下 B 的原调用和 Worker 保留。整个 Runner 退出会同时终止两边。重开 A 后拒绝旧代次观察，新 Worker 可从首轮开始。以上并发用例在竞态检测下连续通过三次。
- `TestPlatformLateFirstCall` 在旧连接只做过发现的情况下延迟整条请求，修复前出现跨轮调用，修复后旧连接转发零次、新连接一次。另测分帧、排队、撤销和 Worker 销毁后重放。核对运行中进程的命令行和环境、配置归档、Chat 临时文件、工作区、`.grasp/agent-session.json` 和回放事件，未发现合成轮次令牌。配置只给出 `grasp-runner mcp --stdio`，未写入会话地址。

## 实际客户端

下表中的发现以客户端把工具提供给本地模型或完成延迟搜索为据。调用要求服务端确实读取合成历史、模型核对原始消息并返回指定答案，同时出现客户端的完成事件。安装和列出配置本身不计入调用。额外从测试进程树打开 pidfd，检查运行中的参数、环境及临时配置，并在回收后核对退出。

| 真实客户端 | 配置和发现 | 实际调用 | 回收 |
| --- | --- | --- | --- |
| Codex CLI 0.177.4 | 本地命令，Responses 工具列表 | 两轮各一次 | 两个 stdio 和原生进程退出 |
| OpenCode 1.19.6 | 本地命令，Chat Completions 工具列表 | 两轮各一次 | 两个 stdio 和原生进程退出 |
| Claude Code 2.1.346 | 本地命令，Messages 工具列表 | 两轮各一次 | 每轮独立进程退出 |
| CodeBuddy 2.191.1 | 本地命令，`ToolSearch` | 两轮各一次，核对 `DeferExecuteTool` 的目标和参数 | 每轮独立进程退出 |
| DeepSeek Harness 0.2.1-rc.2 | 本地命令，工具列表 | 一轮一次 | 关闭后退出 |

## 协议替身

| 入口 | 配置和发现 | 实际调用 | 回收 |
| --- | --- | --- | --- |
| Codex app-server Python 替身 | 检查 JSON、TOML 和启动参数，先探测 `server/discover`，再握手、列工具，授权前调用被拒 | 双 Chat 同 ID 重叠调用、取消、重开 | 正常关闭及两种异常退出均检查 pidfd |
| Cursor SDK 替身 | 实际 SDK 桥接程序，替代 SDK 包，启动 stdio 并列工具 | 两轮各一次 | 切换原生进程，关闭后退出 |
| Kimi Code、Trae ACP 替身 | 实际适配器，Node.js 模拟客户端，启动 stdio 并列工具 | 各两轮，每轮一次 | 各自保留客户端，逐轮更新 stdio，关闭后退出 |

## 未测范围

未使用厂商账号、外部推理、线上平台或真实数据。未运行真实 Cursor、Kimi Code、Trae 及表外客户端。Kimi 2.4.0 在 [先前握手记录](https://github.com/cocofhu/grasp/issues/1864#issuecomment-8115565000) 中要求认证，本次只验证其协议替身。未覆盖 DeepSeek Harness 的第二轮、厂商常驻进程不支持恢复且持续复用同一条 stdio 的情形、整机内存快照或完整 Docker 切换矩阵。失效连接上的调用会被拒绝。Server 全量测试和覆盖率脚本包含直接创建 SQLite 的用例，未运行。
