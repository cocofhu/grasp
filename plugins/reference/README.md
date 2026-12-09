# @ 引用

引用插件为会话、工作流首页、运行对话和公开预览提供候选搜索、输入中的标签和引用读取。会话、代码托管与产物来源分别登记，GitHub Issue 与 PR 共用搜索通道。

服务端的引用调度由 `server/` 提供，前端选择器和标签由 `web/` 提供。默认构建通过根 `plugins.yaml` 启用引用。数据读取复用核心的会话范围、仓库权限、凭据及产物版本检查，记录由原模块保存。

服务端导入插件契约 `internal/plugin`、引用模块的 `internal/reference/api` 和产物模块的 `internal/artifact/api`，对应 `plugin.yaml` 中的 `coreModules: [reference, artifact]` 与 `provides: [reference-sources]`。产物引用的搜索、固定和读取在 `server/artifact_actions.go` 中实现，通过核心能力槽 `artifactapi.References` 访问产物，不经过核心的 Solo 会话或会话历史。

新增来源时，按现有接口分别在服务端的 `server/source/` 和前端的 `web/source/` 实现并登记。 [引用来源契约](../../server/internal/reference/api/SEAM.md) · [功能级插件开发](../../docs/dev/feature-plugins.md)
