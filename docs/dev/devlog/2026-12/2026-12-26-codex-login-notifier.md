# 2026-12-26 由 Agent Loop 装配 Codex 续期通知

- 日期为 2026-12-26。
- 范围包括 `plugins/agent-loop/codexlogin`、`plugins/agent-loop/plugin.go`、`plugins/agent-loop/architecture.json`、`plugins/agent/credentials/api/codexoauth` 和 `plugins/sandbox` 的登录中心、会话调用与消息目录。
- 续期模块定义 `LoginNotifier`，更新时只传凭据 ID 和已清空刷新令牌的副本，撤销时只传 ID。Agent Loop 启动时注入已有登录中心，在同一处登记登录源。登录中心计算副本版本，按凭据匹配实例，并在下一轮前重试未写入的副本。轮次快照和测试记录只保留令牌指纹。
- 续期逻辑无需依赖沙箱实现。续期途中撤销凭据时，条件写回冲突后不能再返回旧副本。保存成功后或重新登录的后台读取完成后也可能发生撤销。管理器按凭据串行处理更新和撤销，发送前核对内存中的版本，最后一个任务完成后释放对应记录。写入实例时不持有全局锁。单个实例的写入失败需要单独报告，已轮换的凭据仍供其他实例使用。
- 在仓库根目录运行 `go test ./plugins/agent-loop/codexlogin/... ./plugins/agent-loop ./plugins/sandbox/runtime -run '^TestCodex' -count=1`。本地模拟端点只收到一次续期请求，五个匹配实例各写入一次，其他凭据的实例零写入。无匹配实例、撤销、续期失败、部分通知失败及下一轮补写均通过。错误回显合成令牌时日志未包含原文。未接入真实授权服务或真实执行实例。
- 运行 `go test -race ./plugins/agent-loop/codexlogin/internal/app ./plugins/sandbox/runtime -run '^TestCodexLogin(Revoked|ReloginAfterSave|HubRevocation|HubBroadcast|FailureLogs)' -count=10`。在保存或后台读取返回前同步撤销，两条路径均只清除一次，旧副本通知为零次。重新登录只下发新副本，写入失败后撤销也不会补写旧副本。
