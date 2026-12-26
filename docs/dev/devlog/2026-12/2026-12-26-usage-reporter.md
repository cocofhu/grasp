# 2026-12-26 实时执行和断线恢复共用用量上报接口

- 日期：2026-12-26
- 范围：`plugins/identity/usage/`、`plugins/identity/plugin.go`、`plugins/sandbox/`、`plugins/agent-loop/`、`cmd/grasp/plugins_gen.go`，以及报表和平台状态测试。
- 做了什么：Identity 将同一个 `usageinput.Reporter` 注入 Sandbox 和 Agent Loop。Sandbox 在合并登录重试的各次消耗前逐次上报。恢复连接后，Agent Loop 用原始 ACP 操作 ID、时间、状态、会话、沙箱和模型分项上报。移除了旧的 `Writer`、`Entry` 和双向转换，保留原账本的回执、计价和日志重放逻辑。
- 为什么：同一次调用可能先后由两个执行入口观察到。账本继续按来源、会话和操作 ID 去重，独立调用的分项和时间即使完全相同也能分别入账。
- 如何验证：从仓库根目录运行 `go test ./plugins/agent-loop/execution/session -run '^TestUsageReporterAcrossLiveAndRecoveredTurns$' -count=1 -v`。本地 ACP WebSocket 和 SQLite 测试中，同一回执恢复后仍有 2 条模型事件、1,875,000 个 token、7.625 美元。第二次独立执行后有 2 张回执、4 条事件，输入、输出、缓存读、缓存写分别为 2,000,000、1,000,000、500,000、250,000，合计 15.25 美元。账本和报表测试、三种数据库的结构快照与分页读取测试通过。
