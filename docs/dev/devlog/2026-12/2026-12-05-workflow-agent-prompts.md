# 2026-12-05（工作流 Agent 的平台提示词按节点语言生成）

- 日期为 2026-12-05。
- 范围涵盖 `server/internal/models/prompts.go`、`models/handoff.go`、`internal/handoff`、`runtime/acp_prompt.go`、`acp_ensure.go`、`acp_react.go`、`acp_review_git.go`、`acp_visitor.go`、`context_handoff.go`、`chat_commands.go`、`engine/review.go`，新增 `prompts/locales/<lang>/{contract,runtime,handoff,common}.json`。
- 迁移的是工作流 Agent 从平台收到的全部协议文字：十种产物契约、澄清 / 计划进度 / 预览 / 页面操作 / Live / 浏览器上传 / 完成标记契约，确认流转与复审定稿、提交收尾，各类补写重试（完成标记、结构化产物、计划项、待确认问题、环境确认、根因一致性），卡住重试说明，上下游交接，沙箱资源、时限、仓库布局、运行输入，会话恢复，以及中断后重建会话时的对话交接。语言取 `NodeReq.Language`，即 Run 启动时冻结在节点上的语言。
- `models` 的提示词常量改为按语言取文的函数（`SchemaContract`、`PlanIncompleteRetryFor` 等多了语言参数），常量本身删除，避免绕过语言直接引用。`handoff.Render` 新增 `Options.Language`；说明、角色名、省略说明和截断标记都按该语言取文，长度预算也按实际文字计算，英文交接同样不超过上限。新增 `lang.Supported` 列出全部语言。
- 英文文案引用界面按钮时使用英文界面的实际文字（如 “Confirm & continue”、“Computer”）；分钟数和省略条数按单复数变化。
- 中文逐字不变：迁移前对原代码录制 `runtime/testdata/prompts/zh-CN` 的 13 份快照（72 KB，覆盖三类 Agent 开场、澄清开场 / 恢复 / 确认、全部产物契约、复审与 Live 附加段、全部重试、各段落和交接截断），迁移后逐字节一致。英文快照用同一组夹具录制，其中的中文只来自夹具里的用户内容。另有引擎测试确认英文 Agent 的节点请求带上 `en`。
- 未处理：节点失败时写给界面的文字（如「计划未全部完成」、`ReactTurn.Msg` 中的失败提示，这些文字已存入历史对话并被前缀识别），`mcp/outcome.go` 中 `node_complete` 的校验错误（暂按中文渲染目标列表，与整句一致），其余 MCP 工具文案、Live 请求与上下文、角色包，按 #1445 后续批次处理。
- 验证：Go vet 与全量测试；`i18nguard` 基线收紧（`models` 194→139，`runtime` 132→79，`handoff` 6→0）。
