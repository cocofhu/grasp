# 会话、消息与队列

[Conversation](plugin.yaml) 保存会话记录、消息、轮次请求和回执。所有构建配置都包含它。用户在发送后断线时，服务可以按原请求 ID 查询接收结果，执行节点也可据持久化状态恢复待处理任务。

共享会话由服务端在创建时确定。项目所有者明确授予成员执行权限后，新建的顶层会话进入项目共享范围。侧聊沿用来源会话的可见范围。成员不能直接打开所有者原有的私聊，但可以用 @ 引用本项目的这些会话，让助手读取所引用的历史。项目所有者和当前获准执行的成员可以接续共享对话，发送者显示在消息上。移除全部执行成员后，新建顶层会话恢复私有，原共享会话仍保留标记，将来获准的成员可读到它们。

首页提交草稿时会先创建工作区，再创建会话。工作区名称属于项目资料，后续授权也会使它可见。自动名称使用本地化的任务标签和工作区请求编号的前八位，重试时沿用同一个名称。两个请求都传入开始编辑时的可见范围，收到共享范围变更提示后，用户确认并重新发送才会继续。

共享沙箱中的工作目录、运行进程和已登录的浏览器会话可能包含敏感内容。请只向可信协作者开放执行权限。私聊历史的访问限制不隔离沙箱内的文件。

[Register](plugin.go) 在基础服务阶段接收上下文、并发上限 `Inputs.MaxConcurrentTurns`、Storage 和可选的 Redis 通知和临时增量能力。`Outputs` 提供队列、会话记录、消息通知、平台状态和引用索引。Sandbox 通过 `ProjectSessions` 读取和恢复项目下的会话关联。Preview 通过 `PreviewQueries` 获取限定账号和项目的分页查询，以及回收时保留的全部会话 ID。Agent Loop 通过 `FileDeliveryReplies` 取得交付能力。任务写入继续在事务内检查认领状态。Artifact 通过 `conversation.lock-session` 获取会话写入锁，通过 `conversation.artifact-sessions` 取得限定归属的会话 ID 和标题。数据库连接的生命周期由 Storage 管理。

[会话路由](routes/routes.go) 和 [Web 入口](web/plugin.ts) 分别登记接口与主界面组件。会话插件协调项目切换、未读提示、用量统计和退出后的本地清理。

## 项目内查找

侧栏放大镜使用当前项目的会话列表匹配任务名、标题和编号。浏览器通过 `POST /api/conversations/search` 提交 `projectId`、`query` 和可选的 `cursor`。服务端按当前用户的会话列表权限重新确定范围，读取已发布的用户和助手消息正文。每页最多查找 100 条消息，返回命中片段和下一页游标。空结果也可能带有游标。

预览通过 `GET /api/conversations/:id/messages?around=<messageId>` 读取命中消息附近的记录。它沿用会话历史的鉴权逻辑，不发起聊天订阅，也不启动沙箱。

## 从请求到恢复

1. [New](service.go) 从 Storage 取得数据库，按 `cfg.Engine.MaxConcurrentTurns` 打开待处理队列，创建记录和通知服务。
2. [队列](queue/MODULE.md) 维护请求回执、执行租约与事件游标。[Agent Loop](../agent-loop/README.md) 取得执行权后才向运行中的 Agent 派发任务。
3. [记录模块](records/MODULE.md) 负责消息和历史数据。[通知模块](notification/MODULE.md) 负责用户通知，和节点之间的队列唤醒分开处理。

普通聊天提交在用户消息、队列条目和回执同事务提交后返回 HTTP 202。同一业务域和会话内，使用原客户端消息号和相同内容重发会返回原消息 ID。等待期间只有队列展示输入，消息历史、引用和 Agent 上下文要到轮次开始才可见。撤销后保留回执，重发不会恢复已撤销的轮次。

普通页和嵌入页提交的标注只包含网页取点信息。每条消息最多保留 8 个具有有效选择器的元素。消息历史仍可展示旧字段路径、摘录和备注。内部诊断接口 `GET /api/conversations/:id/env` 供会话所有者核对环境变量名称和来源，响应中没有变量值。

普通页和嵌入页共用[聊天订阅](web/lib/conversation/useConversationChat.ts)和[消息合并规则](web/lib/conversation/conversationMessageSync.ts)。发送时用 `clientMessageId` 关联回执，再用 `userMsgId` 对齐队列和历史。重新订阅当前会话时，`streamId` 和 `after` 指向已处理的会话事件。快照中的 `turnSeq` 是服务端进度，页面只在合入当前消息的连续增量后推进自己的轮次位置。Server 换代时保留这个位置和前文，遇到缺口就从已处理的位置重新订阅。刷新后的新页面从头接收活动轮次。带轮次 ID 的成功终态可替换临时回复，中途交付的附件无法单独证明回复已经完成。

实时连接断开后，页面核对当前会话详情，在进度变化、回执待确认或重新连接时补读历史。已受理的请求不会因重连自动重发。离开会话会取消该页的订阅和定时检查。

## 可选依赖与工具

队列通过 [Wakeups](queue/wake.go) 接收通知，通过 [DeltaStore](queue/deltas.go) 的 `queue.deltas` 能力按会话、轮次和原序号读取或暂存增量。SQL 事件日志仅记录这些增量的引用。[Inputs.Wakeups](plugin.go) 用 `cap:"queue.wakeups" optional:"true"` 声明可选依赖。若产品包括 [Redis](../redis/README.md)，生成器将其 `Outputs.Wakeups` 填入 `Inputs.Wakeups`。未编入时传 `nil`，队列仍可轮询。所有构建都必须设置 `GRASP_REDIS_URL` 以供设备登录使用。

[tools.Bind](tools/tools.go) 提供 `ask_question`、`ask_form` 和 `get_history`。[提问与表单](tools/interaction.go) 校验字段、分配缺失的 ID，再通过 `Inputs.StoreInteraction` 将整批内容交给 [Agent Loop](../agent-loop/execution/session/turn_events.go)。写入前复核平台凭据、当前轮次和执行权。同一轮的问题与表单保存在同一条助手回复中。工具和会话记录通过 [api/interaction](api/interaction/questions.go) 共享数据类型。

`Inputs.GetHistory` 接收 [Agent Loop 的历史处理函数](../agent-loop/history/tool.go)。`get_history` 和 `read_reference` 共用[工具参数解析](api/historyargs/parse.go)和[分页默认值](records/api/message/history_request.go)，会话范围由调用凭据和已保存的引用决定。若历史记录存在但工具不可见，请同时检查 [MCP](../mcp/README.md) 的会话授权。

## 从页面追到请求

[浏览器入口](web/plugin.ts) 将 `/dashboard` 声明为首页，同时登记会话、通知和用量页。选中 [Page Harness](../page-harness/README.md) 时还会登记聊天、图片和演示的嵌入页。[页面](web/views/)调用[会话、通知、预览和报表客户端](web/api/)。会话记录、通知和平台状态的接口定义在 [OpenAPI](openapi/paths/)，用量统计与定价见 [Usage](../usage/README.md)，执行与预览操作见 [Agent Loop](../agent-loop/openapi/paths/)。

[web/contracts](web/contracts/) 提供会话状态、引用输入和预览通信接口。插件通过 `conversation.panel` 提供会话侧栏插槽。[面板注册表](web/lib/chat/conversationPanelRegistry.ts) 按产品选择解析面板，[工具栏注册表](web/contracts/conversationToolbarRegistry.ts) 接收扩展按钮。新增面板或工具栏按钮时，在提供方的 `web/plugin.ts` 登记，避免会话直接导入可选插件的组件。

[浏览器词典](locales/) 维护页面、导航、授权说明和错误文案。[服务端消息](messages/) 与[错误分类](errors.yaml)分别管理服务端显示内容和可供程序判断的错误标识。

## 边界与评审

[记录层](records/internal/store/session_access.go)维护会话归属、消息、回执和读写条件。`Conversation.UserID` 保存会话所有者的稳定账户标识，当前使用 Identity 不可变的用户名。空值只用于内部会话，不向个人产物目录公开。工作区删除后保留的只读历史仍按会话所有者读取。会话列表、引用和收件箱在分页前限定归属，写操作保留各自的状态和版本判断。执行时机由 Agent Loop 决定，写入时仍需在事务内核对当前轮次的执行权。修改归属规则时，同时检查列表、详情、引用和[工作区删除后的只读历史](../agent-loop/execution/session/workspace_removal_test.go)。

站内收件箱按当前会话的关闭与异常状态查询。单轮回复完成不等于会话关闭。新增侧聊通过[会话列表](web/contracts/useConversations.ts)刷新到右上角卡片，Redis 唤醒只通知服务节点。评审收件箱时用真实响应对照页面状态、筛选与未读数，并检查长历史下的小页查询。

## 验证

前端测试使用 [Web 工程](../web/README.md) 的依赖，首次运行前在仓库根目录执行 `npm --prefix web ci`。

在仓库根目录验证轮次被接管后，原执行者无法覆盖新的队列状态。默认使用 SQLite，其他数据库需要对应的测试连接。

```bash
go test ./plugins/conversation/queue -run '^TestExecutionFencing$' -count=1
(cd web && npm test -- ../plugins/conversation/web/components/chat/ConversationWorkspace.test.ts ../plugins/conversation/web/api)
```
