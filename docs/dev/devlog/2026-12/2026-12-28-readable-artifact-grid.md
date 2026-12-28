# 2026-12-28 会话网格与工具按可读版本列出产物

- 日期：2026-12-28
- 范围：`plugins/agent/api/tool`、`plugins/artifact`、`plugins/conversation/records`、`plugins/http/handlers`、`plugins/mcp`、`cmd/grasp`、`web`
- 做了什么：#1870 统一工具目录、会话列表与资源面板的授权选择。按 ID 和版本合并自有、分享和引用来源，保留原引用。分页游标只表示排序位置。网格按版本打开卡片、恢复标签和缓存摘要，收到的版本只走会话下载。报告截图和 Mermaid 备用图跟随会话可读版本。工具在分页前核对引用授权。历史版本请求按当前版本区分，迟到的旧列表不会覆盖固定版本。
- 为什么：同名文件与历史版本可同时出现。仅按 ID 缓存会让两个预览互相覆盖，账户级的最新内容还可能超出接收会话的授权。
- 如何验证：运行 `TestReadablePageSourcesAndCursor`、`TestConversationReadableGrid` 和 `TestRunnerPinnedReference`。用打包 Runner、隔离 PostgreSQL 和 Redis 运行 `TestIsolatedRunnerGetArtifact` 的两个分支，核对授权前、授权中、撤回后的 `items`、引用身份和按 ID 读取的限制。在浏览器运行 `web/e2e/artifact-files.spec.ts` 的会话网格用例，对照两份同名 HTML 的摘要和预览正文，撤回其中一个版本后刷新。另用 `conversation-workspace.spec.ts` 检查固定与应用入口。补充 `TestGridReferenceRequiresCompanionToolBeforePaging` 及同一面板内的截图撤权、历史请求迟到和固定旧版本回归。
