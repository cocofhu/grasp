# 2026-12-05（回放给 Agent 的平台文字按语言生成）

- 日期为 2026-12-05。
- 范围涵盖 `models/models.go`（标注块）、`models/graph.go`（`SteerText`）、`sandbox`（`Sandbox.Language`、`ACPClient.WithLanguage`、`ChatResult`、`EventLogReader`、`AggregateFrames`、`NewReply`）、`pagebridge/hub.go`、`chatcmd/command.go`、`runtime/acp_react.go`、`runtime/acp_visitor.go`、`services/conversation_history.go`、`handlers/app_preview_*.go`、`engine/review_session.go` 等调用方，以及 `web/src/lib/inbox/clarifyEmptyFail.ts`。
- 用户消息的标注块、回合中补充的附件行、页面操作错误、`/skill` 指令和回合失败提示，都按读取方 Agent 的语言生成。沙箱在 `runSession` 处绑定节点语言，回合记录、事件日志回放和时间线采集沿用；Solo 历史、预览分享的回放用会话语言。
- `RenderAnnotations` 原来把“页面元素”同时用作显示文字和判断条件，改为单独的布尔值；迁移前对原代码录制 18 组标注与附件输出（`models/testdata/annotations_zh.json`），迁移后逐字节一致。
- 失败提示的分类依赖结构化的 `FailureKind`，中文前缀识别只兜底旧记录；前端去除提示外壳的正则同时识别英文前缀。
- 未处理：Solo 会话状态与 GitHub 搜索提示、引擎输出节点的展示卡片等只给界面的文字，留给界面 i18n。
- 验证：Go vet 与全量测试；前端类型检查、eslint 和 6,297 项测试；`i18nguard` 基线 `pagebridge` 8→0、`models` 44→25、`runtime` 79→62、`chatcmd` 7→6。
