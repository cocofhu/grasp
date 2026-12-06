# 2026-12-05（Agent 与工作流语言快照）

- 日期为 2026-12-05。
- 范围涵盖 `server/internal/lang`、Agent 与工作流的保存和导入导出、Run 与 Solo 会话、MCP Host 和 API、前端数据类型及导出。
- 在 Agent 的 `agent.json` 和工作流版本的 `graph` 中支持 `zh-CN`、`en`。工作流的语言优先，未设置时跟随各 Agent。Run 将实际语言存在节点快照中，Solo 将语言存在会话中。MCP 从对应的持久化快照恢复，缺失的旧值按中文处理。
- 固定会话语言可让后续双语提示词与工具文案在编辑配置或重启服务后继续使用同一语言。编辑器保存草稿与导出版本时携带语言字段。
- 用语言优先级矩阵、Agent ZIP 和工作流往返、草稿与发布版本、Run 与 Solo 编辑后保留快照、MCP 重启恢复等用例验证。Go 全量测试、核心覆盖率、前端单测覆盖率、类型检查、构建、文档构建与审计均通过。完整 Docker Agent 矩阵交由 `agent-switching` 检查，本机无权访问 Docker daemon。
