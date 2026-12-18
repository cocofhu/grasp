# 工作区改动

在 `build-plugins.yaml` 中启用 `workspace-changes` 后，聊天工具栏会显示「改动」。点击可以查看当前工作区内各仓库相对初始快照的文件差异，也可以在沙箱运行期间手动刷新。

同一工作区的会话共用一份记录。它包含手动编辑和多个助手的改动，无法据此判断某个助手具体改了哪些文件。子工作区单独记录。

前端通过 `FeatureRegistry.registerConversationWidget` 注册工具栏入口。服务端通过 `changesapi.Feature` 启用快照和查询。[核心模块](../../server/internal/workspacechanges/MODULE.md) 负责按会话校验访问权限、读取对应目录、保存对比结果以及清理旧快照。
