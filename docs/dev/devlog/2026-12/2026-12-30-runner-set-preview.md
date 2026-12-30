# 2026-12-30 Runner 使用本轮 MCP 工具授权

- [#2091](https://github.com/cocofhu/grasp/issues/2091) 中，项目助手在 Agent Studio 获得授权后，仍无法调用 `set_preview`、`ask_question` 和 `ask_form`。修复前的逐项测试中，这三个工具均未出现在启动列表。
- `plugins/mcp/host/platform.go` 和 `listed.go` 删除了 Runner 单独维护的工具名单。启动时根据配置列出已安装且已授权的工具。实时发现和调用使用校验后的轮次授权。保留会话、令牌、工具权限和侧聊角色检查。
- 清理 `plugins/mcp` 和 `docs/content` 中容易混淆的交互说明。提问和表单工具将内容写入助手回复，用户提交答案后再开始下一轮。Gateway 路由、助手模板和默认授权保持原样。
- 运行 `go test -count=1 ./plugins/mcp/... ./plugins/http/router ./plugins/agent/api/grants`。完整构建的 14 个工具逐项验证启动发现、实时发现、调用分发和撤权。`TestRunnerRequiresTurn` 检查问题与表单的实际解析和写入次数，同时覆盖错误令牌、跨会话及诊断授权。`TestRunnerPreviewRequiresTurnGrant` 检查预览参数及撤权后不再登记。
- 本地临时集成测试使用打包的 `grasp-runner mcp --stdio`、Runner HTTP 入口和 SQLite。模拟客户端分三轮验证两项都授权、只授权表单和全部撤权。首轮的题目与表单保存在同一条回复，第二轮只保存表单，第三轮没有写入。另三轮验证端口与路径、外部网址和撤销预览权限。使用模拟轮次凭据，未连接真实 Cursor。
