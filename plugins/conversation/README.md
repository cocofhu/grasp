# 会话、消息与队列

[Conversation](plugin.yaml) 保存会话记录、消息、轮次请求和回执。所有构建配置都包含它。用户在发送后断线时，服务可以按原请求 ID 查询接收结果，执行节点也可据持久化状态恢复待处理任务。

[Register](plugin.go) 在基础服务阶段接收上下文、并发上限 `Inputs.MaxConcurrentTurns`、Storage 和可选的 Redis 通知能力。`Outputs` 提供队列、会话记录、消息通知、报表和引用索引。Artifact 通过 `conversation.lock-session` 获取会话锁。数据库连接的生命周期由 Storage 管理。

[会话路由](routes/routes.go) 和 [Web 入口](web/plugin.ts) 分别登记接口与主界面组件。会话插件协调项目切换、未读提示、用量统计和退出后的本地清理。

## 从请求到恢复

1. [New](service.go) 从 Storage 取得数据库，按 `cfg.Engine.MaxConcurrentTurns` 打开待处理队列，创建记录和通知服务。
2. [队列](queue/MODULE.md) 维护请求回执、执行租约与事件游标。[Agent Loop](../agent-loop/README.md) 取得执行权后才向运行中的 Agent 派发任务。
3. [记录模块](records/MODULE.md) 负责消息和历史数据。[通知模块](notification/MODULE.md) 负责用户通知，和节点之间的队列唤醒分开处理。

## 可选依赖与工具

队列只依赖 [Wakeups](queue/wake.go) 中的 `Notify` 和 `Watch`。[Inputs.Wakeups](plugin.go) 用 `cap:"queue.wakeups" optional:"true"` 声明可选依赖。若产品包括 [Redis](../redis/README.md)，生成器将其 `Outputs.Wakeups` 填入 `Inputs.Wakeups`。未编入时传 `nil`，队列仍可轮询。此时显式设置 `GRASP_REDIS_URL` 会使启动失败。

[tools.Bind](tools/tools.go) 提供 `ask_question`、`ask_form` 和 `get_history`。若历史记录存在但工具不可见，请同时检查 [MCP](../mcp/README.md) 的会话授权。

## 从页面追到请求

[浏览器入口](web/plugin.ts) 将 `/dashboard` 声明为首页，同时登记会话、通知、用量和聊天、图片、演示的嵌入页。[页面](web/views/)调用[会话、通知、预览和报表客户端](web/api/)。会话记录、通知、用量的接口定义在 [OpenAPI](openapi/paths/)，执行与预览操作见 [Agent Loop](../agent-loop/openapi/paths/)。

[web/contracts](web/contracts/) 提供会话状态、引用输入和预览通信接口。插件通过 `conversation.panel` 提供会话侧栏插槽。[面板注册表](web/lib/chat/conversationPanelRegistry.ts) 按产品选择解析面板，[工具栏注册表](web/contracts/conversationToolbarRegistry.ts) 接收扩展按钮。新增面板或工具栏按钮时，在提供方的 `web/plugin.ts` 登记，避免会话直接导入可选插件的组件。

[浏览器词典](locales/) 维护页面、导航、授权说明和错误文案。[服务端消息](messages/) 与[错误分类](errors.yaml)分别管理服务端显示内容和可供程序判断的错误标识。

## 验证

前端测试使用 [Web 工程](../web/README.md) 的依赖，首次运行前在仓库根目录执行 `npm --prefix web ci`。

在仓库根目录验证轮次被接管后，原执行者无法覆盖新的队列状态。默认使用 SQLite，其他数据库需要对应的测试连接。

```bash
go test ./plugins/conversation/queue -run '^TestExecutionFencing$' -count=1
(cd web && npm test -- ../plugins/conversation/web/components/chat/ConversationWorkspace.test.ts ../plugins/conversation/web/api)
```
