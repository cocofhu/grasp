# 工作区改动

[工作区改动](plugin.yaml) 在 `full` 和 `development` 的聊天工具栏显示「改动」。点击可以查看当前工作区内各仓库相对初始快照的文件差异，也可以在沙箱运行期间手动刷新。`headless` 保留服务端接口，`minimal` 移除整个插件。

同一工作区的会话共用一份记录。它包含手动编辑和多个助手的改动，无法据此判断某个助手具体改了哪些文件。每个工作区单独记录。

## 从工作区到工具栏

1. [Storage](../storage/plugin.go) 提供数据库和大小上限，[Projects](../projects/plugin.go) 提供工作区锁和仓库成员查询。生成器从两个插件的 `Outputs` 直接填入本插件的 `Inputs`。成员查询只返回已就绪的仓库。
2. [Register](plugin.go) 分别返回观察器和读取器。Agent Loop 接收 [capture.Hooks](../projects/workspaces/api/changes/capture/capture.go)，在每轮执行和[沙箱备份前](module.go)捕获差异，在工作区删除事务内通知插件。
3. [路由](routes/routes.go)直接接收读取器和 [Agent Loop 的项目服务](../agent-loop/project.go)。挂载时取出会话查询和运行目录查询。[请求处理器](httpapi/changes.go)用当前登录用户读取会话，按会话的工作区 ID 选择快照和文件。沙箱复核项目归属和运行状态，只有手动刷新才连接目录。已删除工作区的保留记录仍可读取。
4. [前端入口](web/plugin.ts) 通过 `FeatureRegistry.registerConversationWidget` 注册工具栏按钮。[快照实现](internal/app/workspace_changes.go)、路由和按钮随插件一起裁剪。

## 配置和启停

`Register` 用 `env.DecodeConfig` 读取自己的配置段，省略时每分钟检查一次待回收的归档。以下示例改为每五分钟检查一次。

```yaml
plugins:
  workspace-changes:
    cleanup_interval: 5m
```

间隔必须是正时长，未知字段会使注册失败。修改配置后重启生效。`env.OnStart` 在注册时登记[清理循环](module.go)，宿主启动时先执行一次回收，再按间隔执行。退出时 `Close` 等待后台工作释放资源。归档与保留规则见[服务端模块说明](MODULE.md)。

## 按钮和差异请求

[工具栏入口](web/WorkspaceChangesEntry.vue) 取得当前工作区和会话上下文，打开[差异对话框](web/WorkspaceChangesDialog.vue)。上下文遵循宿主的 [ConversationWidget 接口](../../web/src/plugins/api/conversation.ts)。[请求客户端](web/workspaceChangesClient.ts) 通过 `featureHttp` 请求快照、手动刷新和文件差异。该功能直接挂在会话工具栏，无需单独的页面路由。

[OpenAPI](openapi/paths/changes.yaml) 描述三个操作，快照和文件结构在 [components](openapi/components/)。工具栏标题、对话框和[错误码](errors.yaml)对应的文案来自[浏览器词典](locales/)。移除插件时，按钮、请求客户端和对应的服务端挂载一起移除。

## 边界与评审

记录以工作区为单位，快照与差异不能归因于最后一个发消息的人。工作区的创建、合并与删除仍由 Projects 控制。检查多个会话共享目录、归档和回收并发，以及未编入本插件时项目和会话仍能独立关闭。

## 验证

前端测试使用 [Web 工程](../web/README.md) 的依赖，首次运行前在仓库根目录执行 `npm --prefix web ci`。

在仓库根目录运行以下测试，检查观察器和读取器的装配、会话授权、共享工作区与 Worktree 的查询范围。

```bash
go test ./plugins/workspace-changes/... -count=1
go test ./plugins/http/handlers ./cmd/grasp -run 'TestWorkspaceChanges|TestRetainedWorkspaceHistory|TestCompiledRuntimeBindings' -count=1
(cd web && npm test -- ../plugins/workspace-changes/web/workspaceDiffHighlight.test.ts)
```
