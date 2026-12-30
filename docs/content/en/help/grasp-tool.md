---
title: Built-in MCP tools in grasp-tool
navTitle: Built-in MCP tools
description: Grant side chat tools, artifacts, questions and preview registration separately.
section: use
order: 36
keywords: [MCP, grasp-tool, tool catalog, artifacts, previews, conversation history, create_session, list_sessions, send_message, get_messages]
---

Configure `grasp-tool` and individual grants in [Agent Studio](/en/help/agent-studio/#capabilities). A `?` marks optional arguments below. Check the current chat’s tool definitions for availability and full schemas. MCP clients can use `tools/list`.

In a project sandbox, the Runner keeps the platform token in memory. Leave the token and chat endpoint out of the agent configuration.

Compatible Codex and Cursor sessions can keep the same agent process across turns. Each new turn receives its own grant. A steer joins the current turn and uses its grant. Older Codex threads, Codex configurations with custom tool restrictions and other clients can still use `grasp-runner mcp --stdio`. A configuration change or a sandbox resume may require a process restart.

Each call to `get_history` uses the conversation bound to the current turn. To read earlier messages, pass the last page’s `next_cursor` as `cursor` with `view="messages"`. A cursor from another Chat or an explicit session selector is rejected. See [Runner network settings](/en/help/security/#addresses).

An agent can list tools before you send a message. Calls require an authorized turn in the current chat. Reconnecting to that turn lets you wait for the original call. Once a turn ends or is cancelled, late requests and replies on its connection cannot carry over to the next turn. A long-running client that supports session resumption may restart before the next turn and continue the same conversation. Closing a chat stops its tool processes while other chats in the project keep running.

If the client fails to start during a tool connection refresh, the sandbox retries startup once with the same session before sending your message. Reconnect to the turn to see the outcome without resending. If startup fails again, the sandbox confirms the message was never sent and moves on to the next queued message. This recovery never repeats a tool call.

## Main and side chats {#handoff}

Grant each tool in Agent Studio. A main chat and its side chats share a working directory and an artifact collection. Each has its own model, credentials, history, grants and queue.

| Tool | Purpose |
| --- | --- |
| `create_session(agentName, requestId, title?, modelId?, configurationId?)` | Open an empty side chat from the main chat. Save the returned `sessionId`. Send the first message separately. |
| `list_sessions()` | List the main chat and its side chats with status, `busy` and queue length `waiting`. A side chat sees only itself and its parent. |
| `send_message(sessionId, message, requestId)` | Queue up to 2,048 characters of plain text from the main chat to one of its side chats. Returns a receipt with a message ID. |
| `get_messages(sessionId, after?, limit?)` | Read a side chat from its parent or the parent from a side chat. Returns published user and assistant text in chronological order. The page size defaults to 20 and ranges from 1 to 50. |

For example, open a side chat for review, then send a request to inspect the current changes. Poll with `get_messages`. Pass the last `nextAfter` as `after` for the same chat. Continue paging while `hasMore` is true. If `busy` is true or `waiting` is positive, check again later. Completion never posts a reply to the main chat or starts a new turn there.

Choose a fresh `requestId` for each creation and send. Retry with identical arguments and ID. Side chats cannot create chats, send messages or read sibling conversations. Use the web interface to work in another workspace.

## Viewing subagents in chat {#subagents}

When an agent delegates work and reports it through the Runner, select the subagent summary in a reply to see the tasks for that turn. The chat menu lists subagents from all loaded turns in the current chat. Load earlier messages to find older tasks.

Open a task to see what the agent shared, such as the assignment, tool steps and final answer. Some agents report only a status. The parent reply can end before the outcome is known. Older replies without subagent events have no tasks to display.

A subagent stays with its parent reply. It has no message box or session ID for `send_message`. To follow up, ask in the original chat or open an independent side chat.

## Artifacts and file delivery {#artifacts}

| Tool | What it does |
| --- | --- |
| `register_artifact(path, operation_id, name?)` | Registers a local file without sending a message. Returns `versionId`, `artifactId`, `revision`, `sizeBytes` and `sha256`. |
| `get_artifact(artifact_id, revision?)` or `get_artifact(ref)` | Returns the absolute local `path`, `artifactId`, `revision`, `name`, `sizeBytes` and `sha256` for a specific revision. |
| `list_artifacts(q?, source?, limit?, cursor?)` | Search by file name or ID. Filter by the latest local versions in this group (`local`), direct grants (`shared`) or attached references (`referenced`). |
| `send_artifact(path, operation_id, name?, caption?)` | Registers a workspace file and attaches it to the current conversation. |
| `send_artifact(artifact_id, operation_id, revision?, caption?)` | Attaches an existing revision without uploading it again. |

Main and side chats share local artifacts. Use the returned `versionId` as `artifact_id` to retrieve, send or pin that exact local revision. For a bare `artifactId`, supply the positive `revision` when retrieving or sending. Choose a path or an ID per send. The attachment keeps its original revision.

The grid and `list_artifacts` distinguish same-name files by ID and revision. One revision can have multiple sources. The tool lists references and their handles only with the `read_reference` grant. Without it, local and shared versions remain visible. This does not affect references in the web grid. The tool returns 24 items by default. Set `limit` to a number from 1 to 100. Read `items`, then pass `nextCursor` as `cursor` with the same filters until the response omits it.

Use the web interface to share a fixed version with another workspace. Each recipient appears once. Its main chat and all side chats can read the version by ID. A reference alone requires its original `ref` and the `read_reference` grant.

The platform checks access to that revision for the current chat before each retrieval. The Runner can reuse a verified copy within the sandbox. Revoking a grant stops future retrieval through that grant. Files already copied may remain on disk. Copy the file to your workspace before editing it.

To register a file, write it inside the current Chat workspace first. Pass a relative path or an absolute path inside that directory. The Runner streams the original bytes, including text, images and archives. The default name is the last path component. A file named `page.html` follows the same rules as any other document and does not change the preview.

Choose a fresh `operation_id` for each operation in a turn. If the response is lost, reuse the original operation ID with the same name and bytes, or the same artifact ID and revision. A retry keeps the first caption and a single attachment. To send the same revision again, use a new operation ID. Both attachments appear in order even if their captions match. The original revision comes back even after another upload. A different payload with that ID is rejected. Oversized or interrupted uploads create no visible revision.

## Conversation, references, and history {#conversation}

| Tool | What it does |
| --- | --- |
| `ask_question(questions)` | Presents single- or multiple-choice questions in a supported conversation, with optional recommended choices. |
| `ask_form(fields, title?)` | Collects text or URLs. |
| `get_history(view?, cursor?, limit?)` | Reads a summary or paginated message snapshot of the current Conversation. |
| `read_reference(ref, view?, cursor?, limit?)` | Reads conversation snapshots or pinned artifact revisions explicitly referenced by the user. GitHub references return commands for reading the linked content. |

## Previews {#preview}

- Use `set_preview(port, path?, label?)` for a running sandbox app or `set_preview(url, label?)` for an external link. Supply either a port or a URL. For a port, `path` defaults to `/` and can include a query, such as `/orders/42?tab=items`.
- Use `pin_artifact(artifact_id, revision?)` to pin an existing artifact in this chat. Get the ID and current revision from `list_artifacts`. Omit the revision to follow edits or supply one to keep that version on display. Pinning leaves attachments and the registered app unchanged.

Choose distinct listening ports for apps in the same project. Each chat keeps its own preview selection. See [App previews](/en/help/preview/).
