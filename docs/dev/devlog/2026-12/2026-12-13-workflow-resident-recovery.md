# 2026-12-13 工作流删除后回收在线沙箱，限制失效会话重试

- 日期：2026-12-13
- 范围：`server/cmd/server` 和 `server/internal/{lifecycle,sandbox,sandboxops,solo,soloflow,engine,run,prompts,handlers}`。
- 做了什么：删除运行和工作流时，在原事务内为所属的驻留沙箱登记 `CleanupPending`，按工作流会话 ID 清理工作区记录并登记两类归档。提交后才销毁沙箱，失败后由原回收任务重试，避免在会话删除后重新归档日志。选择当前 Agent 和提交回合共用会话状态校验。会话失效时按节点重试额度重新打开，耗尽后允许手动重试。旧队列拒绝开场消息时同时清除原输入。
- 为什么：终态运行可以保留在线会话。先删除沙箱记录会丢失销毁地址，先销毁又无法随事务回滚。工作区文件属于会话。已明确拒收的请求会占用调度名额，回执不明确的请求则仍须用原请求 ID 核对。
- 如何验证：在旧提交和修复版用相同的 SQLite、FakeGateway 和故障注入复测。运行 `go test ./internal/{engine,handlers,soloflow/session,workflow,lifecycle,run,sandboxops/resident} ./cmd/server -count=1`。覆盖在线删除、最终写入回滚、网关失败后新服务重试、归档队列与其他会话隔离、单名额调度、原请求重试和拒绝开场后的取消恢复。
