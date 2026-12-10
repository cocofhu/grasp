# 工作区改动

工作区改动插件在 Solo 会话、运行详情和澄清对话中显示 Agent 改动了哪些文件：工具栏的分支按钮打开整个工作区的改动，Solo 输入框上方显示最近一轮完成后的改动，点击文件查看 diff。默认构建通过根 `plugins.yaml` 启用。

前端的入口、对话框、diff 高亮和请求客户端都在 `web/` 中，通过 `FeatureRegistry.registerConversationWidget` 登记到工具栏（`toolbar`）和输入框上方（`composer`）两个位置。宿主只传入通用的会话工作区范围（`ConversationWorkspace`），不认识插件的组件。

服务端的 `server/` 只做一件事：向核心 `workspacechanges` 模块的 `changesapi.Feature` 槽提供启用标记，对应 `plugin.yaml` 中的 `coreModules: [workspacechanges]`。快照表、每轮的捕获规则、清理和查看接口仍由核心模块提供，Run 与 Solo 删除时的清理也不变。未选中本插件的构建不记录轮次快照，6 个查看接口返回现有的“工作区改动不可用”错误，界面不显示入口。

查看接口的处理代码目前仍在核心的 `internal/handlers`，等插件可以登记路由（#1656）后再移入本插件。 [功能级插件开发](../../docs/dev/feature-plugins.md) · [workspacechanges 模块](../../server/internal/workspacechanges/MODULE.md)
