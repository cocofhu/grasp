# @ 引用

引用插件为会话、新建会话页面和预览抽屉提供候选搜索、输入中的标签和引用读取。会话、代码托管与产物来源分别登记，GitHub Issue 与 PR 共用搜索通道。

服务端的引用调度由 `module.go` 提供，前端选择器和标签由 `web/` 提供。默认构建通过根 `profiles/full.yaml` 启用引用。数据读取复用核心的会话范围、仓库权限、凭据及产物版本检查，记录由原模块保存。

服务端导入插件契约 `internal/plugin`、引用模块的 `internal/reference/api`、产物模块的 `internal/conversationwire/artifact/api`、Conversation 模块的 `plugins/conversation/records/api` 和平台层的代码托管接口 `internal/codehosting/api`，对应 `plugin.yaml` 中的 `coreModules: [reference, artifact, platform, conversation]` 与 `provides: [reference-sources]`。五类来源都在插件中实现，核心只提供能力槽：

- 会话：`parts/conversation/actions.go`，通过 `conversationapi.References` 搜索和固定会话，通过 `conversationapi.ReferenceHistory` 渲染摘要并读取被引用的对话；
- GitHub Issue、PR 与 Discussion：`parts/github/actions.go`，通过 `hostingapi.GitHubReferenceCapability` 取得共用的 GitHub 客户端和沙箱会使用的仓库凭据；
- 产物：`parts/artifact/actions.go`，通过 `artifactapi.References` 访问产物。

候选搜索的 3 条路由（`references/search`）由插件的 `http.go` 认领：核心在原位置注册路由，保留中间件，并先完成登录校验和会话或预览抽屉的范围解析，再把范围交给插件处理。未选中插件的构建不注册这些路由。

新增来源时，按现有接口分别在服务端的 `source/` 和前端的 `web/source/` 实现并登记。 [引用来源契约](../../internal/reference/api/SEAM.md) · [功能级插件开发](../../docs/dev/feature-plugins.md)
