# 2026-12-26 MCP 会话授权独立于预览启动

- 日期　2026-12-26
- 范围　`plugins/agent-loop` 的装配、会话执行、历史和预览，`plugins/conversation/records`，`plugins/sandbox/manager`、`plugins/sandbox/records/api`，`cmd/grasp/runtime_plugins_test.go`。
- 做了什么　在插件连接阶段接入 MCP 会话范围和历史读取。会话执行侧按请求读取 Chat、成员、项目沙箱和 Agent 授权。历史查询复核用户、项目、沙箱、Agent、Chat ID 与版本。移除预览服务指针、旧授权查询和沙箱管理器的重复注册，保留原有 Token 格式和工具名。
- 为什么　#1815 要求工具发现和调用可以独立于预览工作。预览可以定位暂停的沙箱，MCP 则只接受当前仍在运行且未等待释放的 Chat。
- 如何验证　在仓库根目录运行 `go test ./plugins/agent-loop ./plugins/agent-loop/execution/session ./plugins/agent-loop/history/internal/app -run '^Test(MCPWithoutPreview|SessionBindingLifecycle|HistoryRechecksChatBinding)$' -count=1 -v`。临时 SQLite 和本地 MCP HTTP 测试验证 `tools/list`、`tools/call` 读取历史以及撤回授权。隔离测试覆盖换用户、撤回成员资格、旧 Chat、项目和沙箱变化。
