# 2026-12-29 清理退役的工作区与交接工具，区分页面授权和侧聊发信

- 日期：2026-12-29
- 范围：`plugins/projects`、`plugins/agent-loop`、`plugins/conversation/records`、`plugins/agent`、`plugins/mcp`、`plugins/artifact`、`cmd/gen-plugins`、`architecture.json`、`docs/dev/project-release.md`
- 做了什么：删除未注册的工作区创建适配器、旧目标查询、首条交接处理器和事务分享回调。用测试夹具构造历史首条消息和排队记录，保留 `HandoffContextID` 的恢复语义、旧工具名识别和拒绝。MCP 的产物写入授权接口只需要 `PinArtifact`，公开 Go 服务的 `ShareArtifact` 标记为弃用。
- 为什么：创建侧聊和发送文字各自校验、单独重试。分享指定版本由用户在产物页操作。向 `send_message` 多传附件在参数校验时就会被拒绝，不能据此判断页面授权是否正确。
- 如何验证：从仓库根目录运行 `go test ./plugins/projects/workspaces ./plugins/mcp/host ./plugins/agent/api/grants ./plugins/conversation/records/internal/store ./plugins/agent-loop/execution/session ./plugins/artifact ./cmd/gen-plugins`。重点检查工作区省略仓库与显式空列表、同组可见范围、消息拒绝无写入、排队重试与历史恢复、按版本授权和撤回，以及无产物插件时不发布分享路由。
