# 2026-12-26 显式引用按已选来源授权读取

- 日期：2026-12-26
- 范围：`plugins/reference`、`plugins/agent-loop`、`plugins/conversation`、`plugins/http`、`plugins/mcp`、`cmd/grasp`、`internal/plugintest` 和构建样例。
- 做了什么：生成装配把搜索与读取能力直接交给引用路由和工具。Agent Loop 按当前会话上下文查找用户消息中的引用。Reference 只向已选来源分派，产物摘录和下载共用归属检查与固定版本解析。删除 MCP Host 的引用读者、历史服务的回调和 HTTP 查询转发。
- 为什么：来源裁剪后不能通过旧句柄访问目标。每次读取都要复核当前授权，文件更新也不能改变用户引用的版本。会话搜索仍只匹配本人的会话标题。
- 如何验证：运行 `go test ./internal/plugintest ./plugins/http/handlers ./plugins/agent-loop/execution/session -run '^(TestCompiledReferenceSources|TestPinnedArtifactDownload|TestConversationReferenceEndpoints|TestReadReferenceUsesPinnedSnapshotAndOwnCursor)$' -count=1`。本地 GitHub 样例检查查询、读取提示和撤权，SQLite 样例在写入 v2 后检查 v1 摘录与分段下载，再撤销工具授权和变更产物归属。运行 `python3 scripts/build-profile.py github-only-reference --output "$(mktemp -d)/github" --verify` 核对裁剪后的依赖、路由和工具说明。构建验证在物理裁剪后运行 `TestScopedReferencesSearchAndPrepare`、`TestSearchReferences` 和 `TestSearchLaunchReferences`，逐项检查已选来源的候选与未选来源的拒绝错误。
