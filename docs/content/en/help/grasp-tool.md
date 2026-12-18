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

A frontend agent might want a colleague to try an API refactor. It can propose a separate checkout, hand off the task, or link the two proposals. **One MCP service offers two separately granted tools** in the folder's default directory and at any depth of child workspaces.

| Tool | When to use it |
| --- | --- |
| `workspace_create(name, branch?, repos?, requestId?)` | Propose a child workspace under the current workspace. Each repository has a `projectId` and optional `baseRef` and `branch`. Use this tool alone to prepare a directory. |
| `agent_handoff(agentName, prompt, spaceId?, workspaceProposalId?, requestId?)` | Suggest `prompt` as a draft for the named agent. The current workspace is the default. Use `spaceId` to select an existing workspace. |

To hand off into a new directory, call `workspace_create` first. Supply its returned `id` as `workspaceProposalId` to `agent_handoff` in the same chat, omitting `spaceId`. This requires both grants. Success means the proposal is pending. The user can cancel or review the destination, repositories and notes before confirming. The recipient starts work only after the user sends the draft. Chat history stays in the original chat.

Users can also choose **Hand off to another agent** directly in chat, write notes or ask the current agent to summarize, then review the draft. See [Folders and child workspaces](/en/guide/workspaces/).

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
| `get_history(view?, cursor?, limit?)` | Reads a summary or paginated message snapshot of the current Solo session. |
| `read_reference(ref, view?, cursor?, limit?)` | Reads conversation snapshots or pinned artifact revisions explicitly referenced by the user. GitHub references return commands for reading the linked content. |

## Previews {#preview}

- Use `set_preview(port, label?)` for a running sandbox app or `set_preview(url, label?)` for an external link. Supply either a port or a URL.
- Use `set_artifact_preview(name)` to pin an existing artifact in this chat.

Choose distinct listening ports for apps in the same folder. Each chat keeps its own preview selection. See [App previews](/en/help/preview/).
