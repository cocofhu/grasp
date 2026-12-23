# 工作区改动

[工作区改动](plugin.yaml) 在 `full` 和 `development` 的聊天工具栏显示「改动」。点击可以查看当前工作区内各仓库相对初始快照的文件差异，也可以在沙箱运行期间手动刷新。`headless` 保留服务端接口，`minimal` 移除整个插件。

同一工作区的会话共用一份记录。它包含手动编辑和多个助手的改动，无法据此判断某个助手具体改了哪些文件。每个工作区单独记录。

## 从工作区到工具栏

1. [宿主](../../cmd/grasp/services.go) 通过 `capture.Workspace` 传入共享数据库、大小上限、工作区锁和仓库成员查询。查询只返回已就绪的仓库。
2. [插件注册](plugin.go)通过 `capture.Observers` 发布读取、绑定和回收能力。沙箱绑定快照捕获，会话服务提供授权后的工作区信息，删除时在原事务内通知插件。
3. [前端入口](web/index.ts) 通过 `FeatureRegistry.registerConversationWidget` 注册工具栏按钮。[路由](routes/routes.go)负责查询、刷新和读取单个快照中的文件。

[清理循环](module.go)在宿主启动后执行首次回收。退出时 `Close` 等待后台工作释放资源。归档与保留规则见[服务端模块说明](MODULE.md)。

## 验证

在仓库根目录运行以下测试，检查缺失依赖、观察器注册和启停过程。

```bash
go test ./plugins/workspace-changes -run '^TestPluginEnablesWorkspaceChanges$' -count=1
```
