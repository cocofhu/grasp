---
title: 内置 MCP 服务 grasp-tool
navTitle: 内置 MCP 工具
description: 分别授予助手新建工作区、交接任务、读写产物、提问和注册预览的权限。
section: use
order: 36
keywords: [MCP, grasp-tool, 工具目录, 产物, 预览, 对话历史, workspace_create, agent_handoff, list_handoff_targets]
---

在 [Agent Studio](/help/agent-studio/#capabilities) 配置 `grasp-tool` 和具体的工具权限。以下签名里的 `?` 表示可选参数，实际可用工具和完整参数以当前会话的 `tools/list` 为准。

在项目沙箱里，Agent 通过本地命令 `grasp-runner mcp --stdio` 启动工具服务。MCP 配置只需要启动命令和参数。平台令牌由 Runner 在内存中保管，无需把令牌或会话地址填入 Agent 配置。

`get_history` 按本轮授权读取所属会话。要向前翻页，设置 `view="messages"`，将上一页的 `next_cursor` 作为 `cursor` 传入。指定其他会话或使用另一个 Chat 的游标都会被拒绝。部署要求见[Runner 访问地址](/help/security/#addresses)。

Agent 可以在发送消息之前列出工具。只有当前对话中已获授权的轮次才能调用它们。接回同一轮可以继续等待原调用。轮次结束或取消后，旧连接上迟到的请求和回复不会进入下一轮。支持恢复原生会话的常驻客户端可能在下一轮开始前重启，保留对话。关闭一个对话会回收它的工具进程，同一项目中的其他对话可以继续运行。

刷新工具连接时，如果客户端在收到消息前启动失败，系统会按原会话重试启动一次。你可以接回这一轮查看结果，无需重发消息。如果重试仍失败，系统会确认这条消息未发送，继续处理后续排队消息。已执行的工具调用不会因此重放。

## 建立工作区与交接任务 {#handoff}

以下工具分别授权，默认关闭。它们使用发起会话所在的项目，在项目的所有工作区都可用。

| 工具 | 作用 |
| --- | --- |
| `workspace_create(name, branch?, repos?, requestId?)` | 在当前项目创建任务及其默认工作区，返回 `taskId`、`spaceId` 和 `ready`。不启动会话。 |
| `list_handoff_targets(query?, after?, limit?)` | 查找本人在当前项目中可交接的其他会话。只返回 `sessionId`、`title` 和 `available`，不发送任务。 |
| `agent_handoff` | 用 `prompt` 传入最多 2,048 个字符的任务。用 `targetSessionId` 指定已有会话，或用 `agentName` 新建会话，二者必选其一。 |

查找仅限当前业务域内的普通对话轮次，嵌入预览不能使用。`targets` 中每个会话只出现一次，同名时按 `sessionId` 选择。当前会话、未运行的会话、已移除的工作区和无法使用的助手或模型均不列出。`query` 按标题或 ID 做不区分大小写的字面匹配。按会话 ID 排序，默认返回 20 项，`limit` 可设为 1 至 50。下一页沿用搜索条件，把 `nextAfter` 传给 `after`，没有 `nextAfter` 时已到末页。

例如，向查到的会话投递一次审阅任务，可使用下面的参数。将示例 ID 换成实际会话和产物的 ID。

```json
{
  "targetSessionId": "conversation-example",
  "prompt": "请审阅第 2 版报告。",
  "requestId": "review-report-2",
  "artifacts": [{ "artifactId": "report", "revision": 2 }]
}
```

- 服务端在提交时重新核对身份、项目和目标状态。已有会话沿用自己的工作区、模型和凭据，按入队顺序执行。待核对时无法交接，请先处理待核对操作。
- `artifacts` 可省略。传入时需要 `share_artifact` 权限，只能列出发起会话创建的 1 至 16 个不同版本。授权仅限指定会话，不随版本更新。入队失败时原有分享不受影响。
- 仅新建会话接受 `workspaceMode`。默认 `inherit` 沿用发起会话当前的工作区。`isolated` 复制当前工作文件，在同一任务下新建独立工作区，还需要 `workspace_create` 权限。

省略 `repos` 时沿用当前工作区已就绪的仓库，传入 `[]` 可创建空目录。也可逐仓指定 `repositoryId`，按需填写 `baseRef`、`branch`、`required`（默认为 `true`）。如果 `ready` 为假，任务尚未启动，请先[处理失败的仓库](/guide/workspaces/#retry)再重试。重试时沿用原 `requestId` 和参数。创建工作区的请求即使尚未就绪，也不能用同一编号更换任务说明或改到其他工作区。省略编号时，同一会话中对同一工具使用完全相同的参数会被视为重试。如需再次执行相同任务，请使用新的编号。

交接回执包含 `handoffId` 和 `status`。工作区尚未就绪时为 `preparing`。入队后为 `queued`，同时返回 `taskId`、`workspaceKind`、`spaceId`、`ready: true` 和 `targetSessionId`。回执丢失时用原参数和请求号重试，不会重复投递或恢复已撤回的分享。聊天记录和附件不会自动转发。发起方无需等待结果，打开目标会话即可查看进度。

## 产物与文件交付 {#artifacts}

| 工具 | 用途 |
| --- | --- |
| `register_artifact(path, operation_id, name?)` | 登记本地文件，返回 `artifactId`、`revision`、`sizeBytes` 和 `sha256`，不发送消息。 |
| `get_artifact(artifact_id, revision)` 或 `get_artifact(ref)` | 获取指定版本，返回本地绝对路径 `path`、`artifactId`、`revision`、`name`、`sizeBytes` 和 `sha256`。 |
| `list_artifacts(q?, source?, limit?, cursor?)` | 按文件名或 ID 搜索。来源可选本会话最新版本 `local`、主动分享 `shared` 或已明确引用 `referenced`。 |
| `send_artifact(path, operation_id, name?, caption?)` | 登记工作区文件并作为附件发送到当前会话。 |
| `send_artifact(artifact_id, revision, operation_id, caption?)` | 发送已登记的指定版本，无需再次上传。 |

两种输入只能选一种。发送工作区文件时，`report.md` 和 `./report.md` 指向同一文件。传 `artifact_id` 时必须同时传正整数 `revision`，不能再传 `path` 或 `name`。用 `list_artifacts` 可查当前版本。附件始终引用发送时的版本，发送不会授予其他会话读取权。

右侧网格和 `list_artifacts` 按 ID 和版本号区分同名文件。同一版本可以有多个来源。助手持有 `read_reference` 才能在列表中看到引用来源和 `ref`。未授予该工具时，仍保留有效的自有和分享来源，网页用户的引用不受影响。工具每页默认返回 24 项，可用 `limit` 选择 1 至 100 项。读取 `items` 后，保持筛选条件，将返回的 `nextCursor` 作为下一次的 `cursor`，直到没有后续游标。

本会话或主动分享的产物可用 ID 和正整数版本号获取。仅有引用时，单独传入列表中的原始 `ref`。引用需要同时授予 `read_reference`，始终指向附加时选定的版本。源文件更新后仍可获取原版本。

每次获取前，平台都会核对当前会话对该版本的权限。Runner 可在同一沙箱复用已校验的副本。权限撤回后，工具不再凭该授权返回路径，已复制的文件可能仍在本地。要编辑文件，请先将副本复制到工作区。

登记产物时，先把文件写到当前聊天的工作区，再传相对路径或该目录内的绝对路径。Runner 流式传输原始字节，文本、图片和压缩包都使用同一个工具。默认取路径末尾的文件名。`page.html` 与其他文档一样，不会自动更换预览。

每次新操作在本轮内使用新的 `operation_id`。响应丢失时沿用原操作号，传原文件名和相同内容，或原产物 ID 和版本。重试只保留一份附件和首次发送的说明。要再次发送同一版本，请换用新的操作号。即使说明相同，两份附件也会按发送顺序显示。即使同名文件已更新，重试仍返回原版本。复用操作号更改名称或内容会被拒绝。超限或中断不会生成可见版本。

## 对话、引用与消息记录 {#conversation}

| 工具 | 用途 |
| --- | --- |
| `ask_question(questions)` | 在支持提问的对话中发出结构化单选或多选题，可标记推荐选项。 |
| `ask_form(fields, title?)` | 收集文本或网址。 |
| `get_history(view?, cursor?, limit?)` | 读取当前 会话的摘要，或按页获取消息快照。 |
| `read_reference(ref, view?, cursor?, limit?)` | 读取用户明确引用的会话快照或固定版本产物。GitHub 引用返回读取命令。 |

## 预览 {#preview}

- 用 `set_preview(port, path?, label?)` 登记沙箱内正在监听的应用，或用 `set_preview(url, label?)` 登记外部链接。二者只能选一个。端口预览的 `path` 默认是 `/`，可以包含查询参数，例如 `/orders/42?tab=items`。
- 用 `pin_artifact(artifact_id, revision?)` 固定当前会话中的已有产物。先用 `list_artifacts` 查看 ID 和当前版本。省略版本时跟随最新内容，指定版本后即使文件更新也展示该版本。固定产物不会添加消息附件或更改已登记的应用入口。

同一项目内运行多个应用时，请为它们选择不同的监听端口。每个会话保存自己的预览选择。见[应用预览](/help/preview/)。
