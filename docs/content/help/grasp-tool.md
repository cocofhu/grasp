---
title: 内置 MCP 服务 grasp-tool
navTitle: 内置 MCP 工具
description: 分别授予助手管理侧边会话、读写产物、提问和注册预览的权限。
section: use
order: 36
keywords: [MCP, grasp-tool, 工具目录, 产物, 预览, 对话历史, create_session, list_sessions, send_message, get_messages]
---

在 [Agent Studio](/help/agent-studio/#capabilities) 配置 `grasp-tool` 和具体的工具权限。以下签名里的 `?` 表示可选参数，实际可用工具和完整参数以当前会话的工具定义为准。MCP 客户端可以通过 `tools/list` 查看。

在项目沙箱里，Runner 在内存中保管平台令牌。无需把令牌或会话地址填入 Agent 配置。

支持按轮调用的 Codex 和 Cursor 可以连续使用同一个 Agent 进程，每条新消息开始执行时单独授权。追加到执行中的消息沿用当前轮次。旧版 Codex 线程、带自定义工具限制的 Codex 配置和其他客户端仍可通过 `grasp-runner mcp --stdio` 使用工具。切换配置或从暂停中恢复时，客户端可能需要重启。

`get_history` 按本轮授权读取所属会话。要向前翻页，设置 `view="messages"`，将上一页的 `next_cursor` 作为 `cursor` 传入。指定其他会话或使用另一个 Chat 的游标都会被拒绝。部署要求见[Runner 访问地址](/help/security/#addresses)。

Agent 可以在发送消息之前列出工具。只有当前对话中已获授权的轮次才能调用它们。接回同一轮可以继续等待原调用。轮次结束或取消后，旧连接上迟到的请求和回复不会进入下一轮。支持恢复原生会话的常驻客户端可能在下一轮开始前重启，保留对话。关闭一个对话会回收它的工具进程，同一项目中的其他对话可以继续运行。

刷新工具连接时，如果客户端在收到消息前启动失败，系统会按原会话重试启动一次。你可以接回这一轮查看结果，无需重发消息。如果重试仍失败，系统会确认这条消息未发送，继续处理后续排队消息。已执行的工具调用不会因此重放。

## 主会话与侧边会话 {#handoff}

在 Agent Studio 分别授权以下四个工具。主会话和侧边会话使用同一工作目录和产物集合，各自保留模型、凭据、历史、工具授权和执行队列。

| 工具 | 用途 |
| --- | --- |
| `create_session(agentName, requestId, title?, modelId?, configurationId?)` | 主会话创建一个空侧聊，保存返回的 `sessionId`。不会自动发送首条消息。 |
| `list_sessions()` | 主会话查看自己和侧聊。侧聊只能看到自己和主会话。结果包含状态、`busy` 和排队数 `waiting`。 |
| `send_message(sessionId, message, requestId)` | 主会话向自己的侧聊发送最多 2,048 个字符的普通文字。返回入队回执和消息 ID。 |
| `get_messages(sessionId, after?, limit?)` | 主会话读取侧聊，侧聊读取主会话。每次按先后顺序返回 1 至 50 条已发布的用户和助手文字，默认最多 20 条。 |

例如，主会话先创建名为「代码审查」的侧聊，再发消息让它检查当前改动。用 `get_messages` 读取结果，将上次的 `nextAfter` 作为同一会话的 `after`。当 `hasMore` 为真时继续翻页。若 `busy` 为真或 `waiting` 大于零，稍后再查。侧聊完成后不会向主会话写入答复或触发新一轮。

创建和发送分别使用新的 `requestId`。重试同一操作时保持 ID 和参数不变。侧聊不能再建侧聊、发送消息或读取另一个侧聊的记录。操作其他工作区请使用页面。

## 在聊天中查看子智能体 {#subagents}

当 Agent 分配任务并通过 Runner 报告进度时，点击回复里的子智能体摘要可以查看这一轮的任务。从聊天菜单打开子智能体列表，可以查看当前聊天已加载的其他轮次。要查找更早的任务，先加载较早的聊天记录。

点开任务可查看 Agent 提供的公开内容，例如任务说明、工具步骤和最终答复。“已完成”表示子任务已经结束，正文可能稍后才到。如果此时主回复仍在生成，列表和详情会显示“正在等待子任务回复…”。主回复结束后，如果已完成的子任务仍无正文，页面会提示“未收到公开回复”。主回复结束本身不代表所有子任务都已完成。

详情中的用时属于这个子任务。无法确定用时时，时间线显示“本轮过程”，统计面板显示“未提供”。过程旁的失败数统计失败的工具调用，子任务仍可能完成。点开回复下方的统计信息可以查看编码工具、模型和用量。Tokens 显示“未单独上报”时，现有记录不足以确定子任务的整轮用量，不能按零计算。旧记录里没有保存的子任务或用量无法补回。

子任务跟随所属回复保存，无法单独发消息，也没有可用于 `send_message` 的会话 ID。需要继续交流时，可以在原聊天中追问，或打开一个独立的侧聊。

## 产物与文件交付 {#artifacts}

| 工具 | 用途 |
| --- | --- |
| `register_artifact(path, operation_id, name?)` | 登记本地文件，返回 `versionId`、`artifactId`、`revision`、`sizeBytes` 和 `sha256`，不发送消息。 |
| `get_artifact(artifact_id, revision?)` 或 `get_artifact(ref)` | 获取指定版本，返回本地绝对路径 `path`、`artifactId`、`revision`、`name`、`sizeBytes` 和 `sha256`。 |
| `list_artifacts(q?, source?, limit?, cursor?)` | 按文件名或 ID 搜索。来源可选本组最新版本 `local`、主动分享 `shared` 或已明确引用 `referenced`。 |
| `send_artifact(path, operation_id, name?, caption?)` | 登记工作区文件并作为附件发送到当前会话。 |
| `send_artifact(artifact_id, operation_id, revision?, caption?)` | 发送已登记的指定版本，无需再次上传。 |

主会话与侧聊共用本组产物。把返回的 `versionId` 作为 `artifact_id` 传入即可取回、发送或固定本组的指定版本。使用普通 `artifactId` 获取或发送时，需同时传正整数 `revision`。发送时只能选择路径或 ID 其中一种，附件保留发送时的版本。

右侧网格和 `list_artifacts` 按 ID 和版本号区分同名文件。同一版本可以有多个来源。助手持有 `read_reference` 才能在列表中看到引用来源和 `ref`。未授予该工具时，仍保留有效的自有和分享来源，网页用户的引用不受影响。工具每页默认返回 24 项，可用 `limit` 选择 1 至 100 项。读取 `items` 后，保持筛选条件，将返回的 `nextCursor` 作为下一次的 `cursor`，直到没有后续游标。

跨工作区时，用户可以在页面分享指定版本。每个工作区只显示一个分享目标，接收方的主会话与侧聊均可按版本 ID 读取。仅有显式引用时需传原始 `ref`，并具备 `read_reference` 权限。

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
