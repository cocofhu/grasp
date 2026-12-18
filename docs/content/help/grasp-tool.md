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

假设前端助手希望另一位助手尝试接口重构。它可以建议创建独立的代码目录、交接任务，或者把两项建议关联起来。**同一个 MCP 服务提供两个独立授权的工具**，文件夹的默认目录与各级子工作区都适用。

| 工具 | 何时使用 |
| --- | --- |
| `workspace_create(name, branch?, repos?, requestId?)` | 在当前工作区下提议创建子工作区。每个仓库用 `projectId` 指定，可分别设置 `baseRef` 和 `branch`。仅准备目录时只需这个工具。 |
| `agent_handoff(agentName, prompt, spaceId?, workspaceProposalId?, requestId?)` | 提议把 `prompt` 作为给指定助手的交接草稿。默认在当前工作区，指定 `spaceId` 可选择已有工作区。 |

要在新目录交接，先调用 `workspace_create`，再把返回的 `id` 放入同一会话的 `agent_handoff.workspaceProposalId`，此时不要再指定 `spaceId`。需要同时授予两个工具。调用成功只代表提议已提交。用户可以取消，或者检查目标、仓库与交接说明后确认。用户发送草稿后，接收方才开始执行。原会话的历史不会随草稿自动转发。

也可以直接在聊天中选择「交给其他助手」，手动填写交接说明或请当前助手整理，再核对内容。位置选择见[文件夹与子工作区](/guide/workspaces/)。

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
| `get_history(view?, cursor?, limit?)` | 读取当前 Solo 会话的摘要，或按页获取消息快照。 |
| `read_reference(ref, view?, cursor?, limit?)` | 读取用户明确引用的会话快照或固定版本产物。GitHub 引用返回读取命令。 |

## 预览 {#preview}

- 用 `set_preview(port, label?)` 登记沙箱内正在监听的应用，或用 `set_preview(url, label?)` 登记外部链接。二者只能选一个。
- 用 `set_artifact_preview(name)` 固定当前会话中的已有产物。

同一文件夹内运行多个应用时，请为它们选择不同的监听端口。每个会话保存自己的预览选择。见[应用预览](/help/preview/)。
