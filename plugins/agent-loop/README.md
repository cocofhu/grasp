# Agent 任务执行与交接

[Agent Loop](plugin.yaml) 把一次用户提交变成会话中可执行、可取消、可恢复的轮次。所有构建配置都包含它。Agent 的定义和模型配置在 [Agent](../agent/README.md)，消息和回执在 [Conversation](../conversation/README.md)。

[Register](plugin.go) 从 `Inputs` 取得凭据、Agent 目录、队列、仓库、成员校验、MCP 和存储。`Outputs.Project` 通过 `agent-loop.project` 提供项目能力。引用插件通过窄接口取得查询范围。只有选中的来源才会请求 `GitHubReferences` 或 `ReferenceHistory`，沙箱驻留服务无需向会话暴露仓库凭据。宿主核对沙箱和会话引用后，先启动 [Agent 管理的 Codex 登录续期](../agent/codexlogin/MODULE.md)，再打开[应用预览](../preview/plugin.go)。

[Project](project.go) 在 `Outputs.Connect` 中校验所选的交付、引用与工作区观察器。`Outputs.LookupAttached` 供[引用插件](../reference/README.md)按当前会话和引用 ID 查询用户消息中保存的来源与版本。`Open` 一次性连接工作区、沙箱和会话，并接入 MCP 按轮授权。完成后宿主才开始恢复项目。

[会话绑定查询](execution/session/bindings.go) 逐次复核会话归属、成员资格和项目当前的沙箱。[平台授权](execution/session/platform_access.go)在派发时绑定当前实例代次、Chat、Worker 和轮次，MCP 逐次取签发范围与 Agent 现有工具授权的交集。注册时，[历史工具](history/tool.go) 绑定同一套查询和原始消息读取服务。生成的装配代码把 `Outputs.GetHistory` 交给会话工具，预览启动前即可读取。读取时再核对 Chat ID 和版本，防止重启前的绑定继续读到消息。

`Project.Open` 接入已交付的附件。[工作区查询](files.go)逐次核对会话当前分配的运行中沙箱，供 Artifact 读取文件。

[会话分配查询](workspace_access.go)在 `Project.Open` 完成后可用。[Preview](../preview/README.md) 在登记端口和代理请求时用它校验当前会话与沙箱的绑定。

## 项目归属与执行

[创建](execution/session/create.go)和[重启](execution/session/lifecycle.go)会话时，Projects 使用当前操作者解析工作区，返回项目记录中的 `ProjectOwner`。Agent Loop 用这个内部值申请项目沙箱。会话创建请求仍按实际操作者去重，在发布事务中仍以原操作者复核项目。当前个人产品要求会话归属与运行环境匹配，恢复和派发继续复核账户状态与任务认领。

## 跟踪一条消息

1. [会话服务](execution/session/service.go) 接入项目、沙箱、Agent 目录、队列和成员检查。创建会话时确认工作区与模型，发送请求时通过[提交逻辑](execution/submit.go)进入队列。
2. [执行模块](execution/MODULE.md) 按会话处理轮次。[停止请求](execution/session/cancel.go)只作用于指定会话中选中的一轮，保留队尾顺序。HTTP 和 WebSocket 共用同一次判断，重试携带原轮次号与控制号。
3. 断线后沿用原请求 ID 查询回执。排查重复回复时，对照[订阅](execution/subscription.go)、[恢复](execution/recovery_process.go)和队列中已有的记录。

## 插件提供的操作

`list_handoff_targets` 是独立的只读授权，默认关闭。[查询](execution/handoff/targets.go)按稳定会话 ID 翻页。同一会话可在侧边栏和项目页显示，查询只读一次会话记录。[会话服务](execution/session/handoff_targets.go)复核当轮授权、工作区与目标模型配置。嵌入页提交的消息保留来源，不能沿用正在查找目标的轮次授权。

[工具绑定](tools/tools.go) 通过 `Outputs.AgentHandoff` 接收 `agent_handoff`。[交接模块](execution/handoff/tools.go) 接受已有会话 ID 或助手名。[已有会话](execution/session/handoff_existing.go)由目标队列的持有者复核来源、项目和模型配置，在同一事务中提交分享、消息和回执。按助手名新建时，首条任务随会话一起入队，默认沿用源工作区。创建独立副本还需要 `workspace_create` 授权，交接时先查已有回执，再核对接收助手及其模型配置，最后申请检出。[Preview](../preview/tools/tools.go) 独立注册 `set_preview`。

## 浏览器与执行接口

用户在 [Conversation](../conversation/web/plugin.ts) 的页面上发起操作。Agent Loop 在服务端执行任务，没有独立的 Vue 页面。排查嵌入聊天请求或预览注册时，查看[会话操作](openapi/paths/conversationops.yaml)和[应用预览](openapi/paths/preview.yaml)的 OpenAPI 定义。预览工具栏脚本归 [Page Harness](../page-harness/README.md)。

[服务端消息](messages/) 供执行流程使用。[浏览器词典](locales/) 提供工具授权说明和[错误码](errors.yaml)对应的提示。更新同一项工具时，记得同步授权名称和说明。

## 边界与评审

负责决定何时派发、取消、恢复或交接。成员有效性由 Identity 提供，持久化执行权由 Conversation 队列提供。修改接管流程时，验证取消的任务不会复活，且在[唤醒前和提交前](execution/session/membership_test.go)重新检查成员资格。[Conversation 的执行记录](../conversation/queue/execution_records.go)分别在消息写入事务内检查有效及已过期的执行租约。会话只通过 [Sandbox 提供的读取与锁定接口](../sandbox/records/api/storage/execution.go)访问沙箱记录，预览只读取当前分配。测试用 [sessiontest.Stores](execution/session/sessiontest/stores.go) 在同一个测试库上装配这些依赖。

## 验证

在仓库根目录验证同一工作区的两个会话独立执行，取消或关闭一个会话后另一个仍能完成任务。

```bash
go test ./plugins/agent-loop/execution/session -run '^TestIndependentTurnsInOneWorkspace$' -count=1
```
