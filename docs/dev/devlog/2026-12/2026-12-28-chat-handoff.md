# 2026-12-28 向已有会话交接任务和固定版本

- 日期为 2026-12-28。
- 范围包括 `plugins/agent-loop/execution`、`plugins/agent-loop/tools`、`plugins/agent/api/grants`、`plugins/mcp/host`、`plugins/conversation`、`plugins/artifact`、`cmd/grasp` 和工具权限说明。
- `agent_handoff` 可选已有会话或按助手名新建。已有会话沿用自己的模型、凭据和队列。提交时核对来源轮次、项目、目标状态和固定产物版本的创建会话。附带版本须同时具备分享授权。
- 为避免丢失回执后重复交接，两个入口使用同一来源请求号和完整参数摘要。在接收方事务中提交回执、队列和必要分享。回滚保留已有分享，重试不恢复撤回的授权。
- 用隔离 PostgreSQL、受控 Gateway 和 CLI 运行 `TestRunnerHandoffVersions`、`TestExistingHandoff` 及既有交接回归。核对空闲、忙碌、待核对、跨入口拒绝、并发重试、固定版本和故障回滚。
- 在 `core-only` 和 `web-without-artifact` 中实际移除 Artifact 源码后，核对交接工具的参数和中英文说明。裁剪版使用独立快照，仍支持两种目标，省去产物参数和分享说明。
