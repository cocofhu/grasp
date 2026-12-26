# Agent 任务执行与交接

[Agent Loop](plugin.yaml) 把一次用户提交变成会话中可执行、可取消、可恢复的轮次。所有构建配置都包含它。Agent 的定义和模型配置在 [Agent](../agent/README.md)，消息和回执在 [Conversation](../conversation/README.md)。

[Register](plugin.go) 从 `Inputs` 取得凭据、Agent 目录、队列、仓库、成员校验、登录中心、MCP、存储、[浏览器配置](settings/)和 [Codex 续期配置](../agent/settings/)。`Outputs.Project` 通过 `agent-loop.project` 提供项目能力。引用插件通过窄接口取得查询范围。只有选中的来源才会请求 `GitHubReferences` 或 `ReferenceHistory`，沙箱驻留服务无需向会话暴露仓库凭据。`env.OnStart` 安装登录钩子并登记清理。完成沙箱对账后，宿主才调用 `StartLogins` 启动续期，并分别[启动应用预览和桌面](previews.go)。

[Project](project.go) 在 `Outputs.Connect` 中校验所选的交付、引用与工作区观察器，并接入 MCP 会话授权和已附加引用的查询。`Open` 一次性连接工作区、沙箱和会话。完成后宿主才开始恢复项目。

[会话绑定查询](execution/session/bindings.go) 逐次复核会话归属、成员资格和项目当前的沙箱。MCP 从正在运行的 Chat 读取 Token 和 Agent 的工具授权。注册时，[历史工具](history/tool.go) 绑定同一套查询和原始消息读取服务。生成的装配代码把 `Outputs.GetHistory` 交给会话工具，预览启动前即可读取。读取时再核对 Chat ID 和版本，防止重启前的绑定继续读到消息。

`Project.Open` 接入已交付的附件和沙箱上传脚本。[工作区查询](files.go)逐次核对会话当前分配的运行中沙箱，供 Artifact 读取文件。

`Project.StartPreview` 向 MCP 绑定应用登记、端口探测和代理所需的沙箱操作。`Project.StartDesktop` 单独启动空闲会话清理，并在 `set_preview` 登记端口成功后异步打开应用。两者各自返回停止函数。停止桌面会取消未完成的显示请求，断开查看会话与浏览器连接，保留沙箱内的页面、应用进程和预览登记。宿主关闭项目时依次释放桌面和应用预览。

## 项目归属与执行

[创建](execution/session/create.go)和[重启](execution/session/lifecycle.go)会话时，Projects 使用当前操作者解析工作区，返回项目记录中的 `ProjectOwner`。Agent Loop 用这个内部值申请项目沙箱。会话创建请求仍按实际操作者去重，在发布事务中仍以原操作者复核项目。当前个人产品要求会话归属与运行环境匹配，恢复和派发继续复核账户状态与任务认领。

## 跟踪一条消息

1. [会话服务](execution/session/service.go) 接入项目、沙箱、Agent 目录、队列和成员检查。创建会话时确认工作区与模型，发送请求时通过[提交逻辑](execution/submit.go)进入队列。
2. [执行模块](execution/MODULE.md) 按会话处理轮次。即使两个会话共用同一工作区，取消其中一个也应只影响该会话的工作进程。
3. 断线后沿用原请求 ID 查询回执。排查重复回复时，对照[订阅](execution/subscription.go)、[恢复](execution/recovery_process.go)和队列中已有的记录。

## 插件提供的操作

[工具绑定](tools/tools.go) 把 `agent_handoff` 和 `set_preview` 加入 MCP。交接时，[接收方](execution/handoff/) 在新会话中执行明确的任务，沿用源工作区或创建独立副本。独立副本还需要 `workspace_create` 授权。[预览](preview/MODULE.md)和[浏览器](browser/MODULE.md)各自维护访问所需的会话状态。

## 浏览器与执行接口

用户在 [Conversation](../conversation/web/plugin.ts) 的页面上发起操作。Agent Loop 在服务端执行任务，没有独立的 Vue 页面。排查嵌入聊天请求、预览注册或浏览器连接时，分别查看[会话操作](openapi/paths/conversationops.yaml)、[应用预览](openapi/paths/preview.yaml)和[浏览器通道](openapi/paths/browser.yaml)的 OpenAPI 定义。预览工具栏脚本归 [Page Harness](../page-harness/README.md)。

[服务端消息](messages/) 供执行流程使用。[浏览器词典](locales/) 提供工具授权说明和[错误码](errors.yaml)对应的提示。更新同一项工具时，记得同步授权名称和说明。

## 边界与评审

负责决定何时派发、取消、恢复或交接。成员有效性由 Identity 提供，持久化执行权由 Conversation 队列提供。修改接管流程时，验证取消的任务不会复活，且在[唤醒前和提交前](execution/session/membership_test.go)重新检查成员资格。[Conversation 的执行记录](../conversation/queue/execution_records.go)分别在消息写入事务内检查有效及已过期的执行租约。会话只通过 [Sandbox 提供的读取与锁定接口](../sandbox/records/api/storage/execution.go)访问沙箱记录，预览只读取当前分配。测试用 [sessiontest.Stores](execution/session/sessiontest/stores.go) 在同一个测试库上装配这些依赖。

## 验证

在仓库根目录验证同一工作区的两个会话独立执行，取消或关闭一个会话后另一个仍能完成任务。

```bash
go test ./plugins/agent-loop/execution/session -run '^TestIndependentTurnsInOneWorkspace$' -count=1
```
