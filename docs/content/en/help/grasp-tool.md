---
title: Built-in MCP tools in grasp-tool
navTitle: Built-in MCP tools
description: Grant workspace creation, task handoff, artifacts, questions and preview registration separately.
section: use
order: 36
keywords: [MCP, grasp-tool, tool catalog, artifacts, previews, conversation history, workspace_create, agent_handoff]
---

Configure `grasp-tool` and individual grants in [Agent Studio](/en/help/agent-studio/#capabilities). The service uses the current chat's endpoint and token. A `?` marks optional arguments below. Use `tools/list` in this chat to check availability and full schemas.

## Prepare a workspace and hand off a task {#handoff}

The two tools have separate grants and run immediately. They use the calling chat’s project, including when it is already in a child workspace.

| Tool | Effect |
| --- | --- |
| `workspace_create(name, branch?, repos?, requestId?)` | Prepare a child of the current workspace and return `spaceId` and `ready`. This opens no chat and sends no message. |
| `agent_handoff(agentName, prompt, spaceId?, workspace?, requestId?)` | Start a new conversation with the named agent and queue the explicit `prompt` as its first message. Limit the task to 2,048 characters. |

To review local changes, omit both location arguments. To use a prepared checkout, pass its `spaceId`. For a fresh checkout, pass `workspace` with `name` and optional `branch` and `repos`. This last option requires both grants. Supply at most one of `spaceId` and `workspace`.

Omitting `repos` selects the parent’s ready repositories. Pass `[]` for an empty directory or list entries with `repositoryId` and optional `baseRef`, `branch` and `required` (default `true`). If `ready` is false, no task has started. [Recover the checkout](/en/guide/workspaces/#retry) and retry. Keep the same `requestId` and arguments on retry. Once the tool reserves a new workspace, changing the prompt or destination requires a new request ID, even while checkout is incomplete. Without a key, identical calls to the same tool in this chat count as retries. Use a fresh key to intentionally repeat a task.

A successful handoff returns `spaceId`, `ready: true` and `targetSessionId` once the message is queued. Only the task text is sent. The new chat has its own history, attachments and tool permissions. The caller neither waits for a reply nor receives the result automatically. Users can open the destination from the notification or **Sandbox info** in the source chat to inspect progress and stop the task.

## Artifacts and file delivery {#artifacts}

| Tool | What it does |
| --- | --- |
| `write_artifact(name, content, kind?)` | Saves a text artifact and returns its `artifact_id`. When omitted, `kind` comes from the file extension. |
| `read_artifact(name)` | Reads an artifact by name when it is accessible in the current chat. |
| `list_artifacts()` | Lists the artifacts visible to the agent in the current chat. |
| `upload_file_artifact(path, name?)` | Imports a file from the sandbox workspace into artifact storage and returns its ID and revision. |
| `send_file(path, name?, caption?)` | Sends a file from the sandbox workspace as an attachment in the current conversation. |
| `send_artifact(artifact_id, revision?, caption?)` | Sends an existing artifact at a pinned revision. Defaults to the current revision. |

## Conversation, references, and history {#conversation}

| Tool | What it does |
| --- | --- |
| `ask_question(questions)` | Presents single- or multiple-choice questions in a supported conversation, with optional recommended choices. |
| `ask_form(fields, title?)` | Collects text or URLs. |
| `get_history(view?, cursor?, limit?)` | Reads a summary or paginated message snapshot of the current Conversation. |
| `read_reference(ref, view?, cursor?, limit?)` | Reads conversation snapshots or pinned artifact revisions explicitly referenced by the user. GitHub references return commands for reading the linked content. |

## Previews {#preview}

- Use `set_preview(port, label?)` for a running sandbox app or `set_preview(url, label?)` for an external link. Supply either a port or a URL.
- Use `set_artifact_preview(name)` to pin an existing artifact in this chat.

Choose distinct listening ports for apps in the same project. Each chat keeps its own preview selection. See [App previews](/en/help/preview/).
