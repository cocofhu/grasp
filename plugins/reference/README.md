# @ 引用

引用插件为会话、新建会话页面和预览抽屉提供候选搜索、输入中的标签和引用读取。会话、代码托管与产物来源分别登记，GitHub Issue 与 PR 共用搜索通道。

服务端的引用调度由 `module.go` 提供，前端选择器和标签由 `web/` 提供。默认构建通过根 `profiles/full.yaml` 启用引用。数据读取复用核心的会话范围、仓库权限、凭据及产物版本检查，记录由原模块保存。

会话仅暴露授权范围和引用读写契约。注册表、查找、去重和实际来源都由插件装配。

- 会话来源位于 `parts/conversation/actions.go`，通过 `conversationapi.References` 搜索和固定会话，通过 `conversationapi.ReferenceHistory` 渲染摘要并读取被引用的对话。
- GitHub 来源位于 `parts/github/actions.go`，通过 `hostingapi.GitHubReferenceCapability` 取得客户端和仓库凭据。
- 产物来源位于 `parts/artifact/actions.go`，通过 `artifactapi.References` 访问产物。

候选搜索的三条路由由 `routes/routes.go` 挂载。HTTP 插件提供已鉴权的用户和查询接口。会话读取检查所有者，启动前的查询按所选仓库解析范围。编译时移除 Reference 会同时移除路由、工具、来源与前端组件。

新增来源时在 `parts/<名称>/` 返回服务端贡献，在 `web/parts/<名称>.ts` 导出组件，随后在插件和选用的构建清单中登记。参见[引用来源契约](api/SEAM.md)和[插件开发指南](../../docs/dev/feature-plugins.md)。
