# 2026-12-27 Runner 通过独立监听读取本会话历史

- 日期为 2026-12-27。
- 范围包括 `cmd/grasp`、`cmd/gen-plugins`、`plugins/{http,mcp,conversation/queue,reference}`，以及部署示例、Agent 验证脚本、中英文帮助和 OpenAPI 类型。
- 做了什么　Server 在发布业务路由前绑定 `server.mcp_listen`，默认 `:8094`。独立路由表只注册平台工具 POST 和构建时选中的固定版本引用 GET。Runner 从原有轮次的私有通道取得 `server.mcp_advertise` 下的会话地址和授权。更换监听需重启。新轮次可使用热更新后的代理地址。浏览器、管理、控制、包交付、Chat 输出和交互均不挂到该监听。
- 为什么　[基线实验](https://github.com/cocofhu/grasp/issues/1865#issuecomment-8119762134) 已证实历史读取器能分页。此次移除实验对临时路由和手工签发的依赖。Server 用路径定位执行记录，核对授权摘要后从持久授权取得会话、轮次和 Worker 代次，再校验当前绑定及工具权限。Chat ID 和工具参数都不能选择会话。
- 如何验证　在 Linux 隔离网络中使用 PostgreSQL 14.25、Redis、测试 S3 和合成数据。使用 Go 1.26.12、Node.js 24、Python 3，提供 `unshare`、`ip`、`socat`、`curl` 及创建网络和 PID 命名空间的权限。将 `TEST_POSTGRES_DSN` 和 `TEST_REDIS_ADDR` 指向一次性本地服务。从仓库根目录执行以下命令。

```sh
export GRASP_TEST_DRIVER=postgres GRASP_TEST_DATABASE="$TEST_POSTGRES_DSN"
rt="$(mktemp -d)"
./scripts/build-sandbox-runtime.sh "$rt"
export GRASP_RUNTIME_BUNDLE="$rt/sandbox-runtime.tgz"
GRASP_RUNNER_NETNS=1 go test -race -count=2 -p 1 -timeout 25m ./cmd/grasp \
  -run '^Test(IsolatedRunnerHistory|RunnerListenerLifecycle|RunnerTurnIsolation|RunnerPinnedReference|CompiledRuntimeBindings|PlatformTurnServers)$'
go test -race -count=1 ./plugins/http/router -run '^Test(Runner.*|PublicRoutesPostgres)$'
go test -race -count=1 ./plugins/conversation/queue ./plugins/agent-loop/execution/session -run '^TestPlatform'
go test -race -count=1 ./cmd/grasp/config ./plugins/mcp/host/... ./plugins/reference/routes
go test -count=1 ./plugins/sandbox/manager ./plugins/sandbox/runtime -run '^Test(PlatformStdioArchives|MCPServersJSONPlatformStdio)$'
```

## 网络和鉴权结果

- `TestIsolatedRunnerHistory` 通过配置文件和生成的服务装配启动受限监听，并在另一端口启动真实业务路由。Runner 子进程的网络命名空间只有回环接口和两个固定的本地字节转发，分别通向本池 WSS 登记和 Server 工具监听。宿主侧业务探针返回 200。Runner 无法连接该业务端口及 Gateway 控制端口，受限入口上的管理、控制、启动包、业务、交互路径返回 404，匿名工具和引用请求返回 401。
- 每轮两个 Chat 共享一个 Runner，两个 Worker 并发执行。使用真实运行包、`grasp-runner mcp --stdio`、轮次签发、HTTP 处理器及数据库读取器。两轮共四个 Worker，八次成功分页，核对十二条消息的 ID、角色、正文及顺序，同时核对会话、快照版本和游标。在两个轮次都有效时交换游标，确认拒绝外部游标和显式会话参数。检查 JSON、TOML、CLI 参数和环境中的平台地址与凭据。
- `TestRunnerTurnIsolation` 用测试 Guest 捕获正常下发的私有请求头，分别验证各自历史成功、两个有效令牌交叉使用返回 401、无引用权限返回 401、完成后重放返回 401。`TestRunnerPinnedReference` 验证按授权下载附加的第一版，拒绝切换会话和通过查询参数改版本。未附加引用返回 404。独立监听冲突阻止发布，正常关闭后端口可复用。

## 客户端与未测范围

上述网络实验使用 Codex app-server 协议替身、模拟资源池库存和检出，Gateway 使用本地登记与私有流测试端。运行包在测试前解包。单独复跑以下命令需要预装客户端，使用本地模型响应、模拟授权和合成历史端点。

```sh
GRASP_PROJECT_E2E=1 go test -count=1 -timeout 20m ./plugins/sandbox/gateway \
  -run '^TestPlatform(StdioRoundTrip|StdioExit|StdioRefreshFailure|AgentMatrixHistory|Native(Client)?History)$'
```

真实 Codex、OpenCode、Claude Code、CodeBuddy 各调用两轮，DeepSeek Harness 调用一轮。Claude Code 第一次版本探测超时，将同一 2.1.346 二进制校验后放到内存文件系统，单独复测通过。Cursor SDK、Kimi Code、Trae 使用协议替身。未连接厂商模型、真实云池或生产服务。未实测集群网络策略、HTTPS 代理和整套容器启动。Server 全量测试及覆盖率脚本包含 SQLite 用例，未运行。
