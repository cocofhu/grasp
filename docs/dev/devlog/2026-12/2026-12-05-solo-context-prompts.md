# 2026-12-05（Solo 上下文按会话语言生成）

- 日期为 2026-12-05。
- 范围涵盖新增的 `server/internal/prompts` 和 `server/internal/i18nguard`，`services/conversation_history.go`、`solo_turn.go`、`solo_reference*.go`、`services/preview.go`、`mcp/conversation_history.go`、`mcp/reference.go`、`mcp/outcome.go`、`engine/review_session.go`、`engine/resume.go`、`handlers/app_preview_guest.go` 和 `web/src/components/solo/ReferenceChip.vue`。
- `prompts` 按语言存放给 Agent 的文字（`locales/<lang>/<file>.json`，键为 `<file>.<name>`，`text/template` 命名参数，`missingkey=error`），加载时要求中英键一致；工具调用语法由 Go 生成后作为参数传入。键是 `keys.go` 中的类型化常量，测试保证与文案一一对应、中英模板参数一致、英文不含中文，`.source-hashes.json` 记录每条英文对应的中文原文，中文改动后须同步英文并运行 `go test ./internal/prompts -update`。
- 迁移的是 Solo 会话交给 Agent 的全部上下文：六种对话前言和本轮消息包装、用户要求汇总、回合中补充与摘录说明、@ 引用块与引用索引（会话、产物、GitHub）、`get_history` 与 `read_reference` 的说明和返回。语言取值：Solo 回合用会话冻结的 `AgentLanguage`；MCP 工具用 `Host.ActiveLanguage`，经 `ConversationHistoryRequest.Language` 交给服务，即读取方 Agent 的语言；工作流复审的引用块用节点语言；分享预览访客对话用沙箱所属 Agent 的语言（`PreviewService.SandboxAgentLanguage`）。
- GitHub 引用因权限失败时，`MessageReference.Error` 改存失败代码（`not_found` / `unauthorized` / `forbidden`），Agent 上下文与界面标签分别按语言翻译；此前存下的中文原因原样显示。
- 中文逐字不变：迁移前先对原代码录制 `services/testdata/solo_context/zh-CN` 和 `mcp/testdata/history_tools/zh-CN.json` 快照，迁移后完全一致；之后新增的两个用例（超长引用摘要截断、GitHub 失败代码）在原代码工作树中另行渲染比对，结果相同。英文快照使用等长英文夹具，所有截断分支都会覆盖，且不得出现任何汉字。另有端到端用例验证英文 Solo 会话发给 Agent 的整轮输入不含中文，以及 MCP 把读取方语言交给服务并以该语言列出工具。
- `i18nguard` 统计各目录非测试 Go 文件中含中文的字符串字面量，数量增加时失败；减少后运行 `go test ./internal/i18nguard -update` 收紧基线。
- 未处理：`solo_turn.go` 中既显示在界面又回填给 Agent 的回合失败文字、GitHub 搜索面板的提示与错误、`models.SteerText` 的附件说明，以及 `models/prompts.go`、`runtime/acp_prompt.go`、其余 MCP 工具文案，按 #1445 后续批次处理。
- 验证：Go vet 与全量测试、错误码与配置文档检查、golangci-lint v2.12（涉及的包 0 问题）；前端 lint、类型检查和 6,287 项测试。全量 Go 测试中 `TestConfirmNotesPendingAutoBeforeReplyReturns` 一次超出 5 秒轮询期限，单独重复 10 次和整包重复 3 次均通过。
