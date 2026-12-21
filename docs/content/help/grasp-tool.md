---
title: 内置 MCP 服务 grasp-tool
navTitle: 内置 MCP 工具
description: 分别授予助手新建子工作区、交接任务、读写产物、提问和注册预览的权限。
section: use
order: 36
keywords: [MCP, grasp-tool, 工具目录, 产物, 预览, 对话历史, workspace_create, agent_handoff]
---

在 [Agent Studio](/help/agent-studio/#capabilities) 配置 `grasp-tool` 和具体的工具权限。服务使用当前会话的端点和令牌。以下签名里的 `?` 表示可选参数，实际可用工具和完整参数以当前会话的 `tools/list` 为准。

## 建立工作区与交接任务 {#handoff}

两个工具分别授权，调用后直接执行。它们使用发起会话所在的项目，在默认目录和各级子工作区都可用。

| 工具 | 作用 |
| --- | --- |
| `workspace_create(name, branch?, repos?, requestId?)` | 在当前工作区下准备子工作区并返回 `spaceId` 与 `ready`。不会新建会话或发送消息。 |
| `agent_handoff(agentName, prompt, spaceId?, workspace?, requestId?)` | 直接为指定助手开启独立会话，将 `prompt` 作为第一条消息加入队列。任务说明最多 2,048 个字符。 |

检查本地改动时，省略位置参数即可使用当前工作区。要使用已准备好的目录，传入它的 `spaceId`。也可以传入 `workspace`，用 `name` 和可选的 `branch`、`repos` 新建工作区并交接，这种方式需要同时获得两项权限。`spaceId` 和 `workspace` 不能同时指定。

省略 `repos` 时沿用上级已就绪的仓库，传入 `[]` 可创建空目录。也可逐仓指定 `repositoryId`，按需填写 `baseRef`、`branch`、`required`（默认为 `true`）。如果 `ready` 为假，任务尚未启动，请先[处理失败的仓库](/guide/workspaces/#retry)再重试。重试时沿用原 `requestId` 和参数。创建子工作区的请求即使尚未就绪，也不能用同一编号更换任务说明或改到其他工作区。省略编号时，同一会话中对同一工具使用完全相同的参数会被视为重试。如需再次执行相同任务，请使用新的编号。

交接成功后，消息一入队就返回 `spaceId`、`ready: true` 和 `targetSessionId`。只发送明确写出的任务说明。新会话有独立的历史、附件和工具权限。发起方不会等待接收方完成，也不会自动收到执行结果。用户可以从通知或原会话的「沙箱信息」打开接收方会话，查看进度或停止任务。

## 产物与文件交付 {#artifacts}

| 工具 | 用途 |
| --- | --- |
| `write_artifact(name, content, kind?)` | 保存文本产物并返回 `artifact_id`。省略 `kind` 时按扩展名推断。 |
| `read_artifact(name)` | 按名称读取当前会话中有权访问的产物。 |
| `list_artifacts()` | 列出当前会话中有权查看的产物。 |
| `upload_file_artifact(path, name?)` | 将沙箱工作区的文件导入产物存储，返回产物 ID 和版本。 |
| `send_file(path, name?, caption?)` | 将沙箱工作区的文件作为附件发送到当前对话。 |
| `send_artifact(artifact_id, revision?, caption?)` | 固定版本发送已有产物，省略版本时取当前版本。 |

## 对话、引用与消息记录 {#conversation}

| 工具 | 用途 |
| --- | --- |
| `ask_question(questions)` | 在支持提问的对话中发出结构化单选或多选题，可标记推荐选项。 |
| `ask_form(fields, title?)` | 收集文本或网址。 |
| `get_history(view?, cursor?, limit?)` | 读取当前 会话的摘要，或按页获取消息快照。 |
| `read_reference(ref, view?, cursor?, limit?)` | 读取用户明确引用的会话快照或固定版本产物。GitHub 引用返回读取命令。 |

## 预览 {#preview}

- 用 `set_preview(port, label?)` 登记沙箱内正在监听的应用，或用 `set_preview(url, label?)` 登记外部链接。二者只能选一个。
- 用 `set_artifact_preview(name)` 固定当前会话中的已有产物。

同一项目内运行多个应用时，请为它们选择不同的监听端口。每个会话保存自己的预览选择。见[应用预览](/help/preview/)。
