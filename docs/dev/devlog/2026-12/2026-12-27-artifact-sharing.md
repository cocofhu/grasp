# 2026-12-27 会话间只读分享指定产物版本

- 日期　2026-12-27
- 范围　`plugins/artifact`、`plugins/conversation/records`、`plugins/agent-loop/execution/session`、`plugins/mcp`、`plugins/agent/api/grants`、数据库快照、生成的装配和 Web 契约、`web/e2e`
- 做了什么　登记文件时记录创建者 Chat，归档版本保留该字段。页面和 `share_artifact` 按会话 ID 顺序加锁，在同一事务中核对来源、目标和准确版本。工具还要复核发起轮次。会话按 ID 和版本读取时，合并直接授权与当前上下文已发布用户消息中的固定引用。
- 为什么　更新后的最新版只属于创建会话，撤回一条主动分享不能误删独立的显式引用。分享不进入接收方的消息或队列。新安装需要同时更新数据库契约和默认工具清单。
- 如何验证　运行 `go test ./plugins/artifact -run TestArtifactShar -count=1 -v`。SQLite、MySQL、PostgreSQL 验证重复授权、隔离、只读、撤回后列表和下载、保留引用与删除。PostgreSQL 另测覆盖写入和重复授权并发。在 Web 目录运行 `npx playwright test e2e/artifact-library.spec.ts e2e/agent-defaults-pinned.spec.ts --project=desktop`，检查历史版本分享与撤回及工具开关。
