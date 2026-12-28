---
title: Built-in MCP tools in grasp-tool
navTitle: Built-in MCP tools
description: Grant workspace creation, task handoff, artifacts, questions and preview registration separately.
section: use
order: 36
keywords: [MCP, grasp-tool, tool catalog, artifacts, previews, conversation history, workspace_create, agent_handoff, list_handoff_targets]
---

Configure `grasp-tool` and individual grants in [Agent Studio](/en/help/agent-studio/#capabilities). A `?` marks optional arguments below. Use `tools/list` in this chat to check availability and full schemas.

In a project sandbox, the agent starts the local tool service with `grasp-runner mcp --stdio`. The MCP entry needs only the command and arguments. The Runner keeps the platform token in memory. Leave the token and chat endpoint out of the agent configuration.

Each call to `get_history` uses the conversation bound to the current turn. To read earlier messages, pass the last page’s `next_cursor` as `cursor` with `view="messages"`. A cursor from another Chat or an explicit session selector is rejected. See [Runner network settings](/en/help/security/#addresses).

An agent can list tools before you send a message. Calls require an authorized turn in the current chat. Reconnecting to that turn lets you wait for the original call. Once a turn ends or is cancelled, late requests and replies on its connection cannot carry over to the next turn. A long-running client that supports session resumption may restart before the next turn and continue the same conversation. Closing a chat stops its tool processes while other chats in the project keep running.

If the client fails to start during a tool connection refresh, the sandbox retries startup once with the same session before sending your message. Reconnect to the turn to see the outcome without resending. If startup fails again, the sandbox confirms the message was never sent and moves on to the next queued message. This recovery never repeats a tool call.

## Prepare a workspace and hand off a task {#handoff}

Each tool has a separate grant, off by default. They use the calling chat’s project from any workspace.

| Tool | Effect |
| --- | --- |
| `workspace_create(name, branch?, repos?, requestId?)` | Prepare a new task and its default workspace in the current project. Return `taskId`, `spaceId` and `ready` without starting a chat. |
| `list_handoff_targets(query?, after?, limit?)` | Find your other eligible chats in this project. Returns only `sessionId`, `title` and `available` without sending a task. |
| `agent_handoff` | Supply a `prompt` of up to 2,048 characters and exactly one destination. Use `targetSessionId` for an existing chat or `agentName` for a new one. |

Discovery is limited to ordinary turns in the same installation. Embedded previews cannot use it. Each chat appears once in `targets`. Use `sessionId` to distinguish identical titles. The current chat, inactive chats, removed workspaces and unusable agents or model configurations are excluded. `query` matches a literal substring of the title or ID, ignoring case. Results are ordered by session ID. The default page size is 20 and `limit` accepts 1 to 50. Repeat the query with `nextAfter` as `after` until `nextAfter` is absent.

To request a review in a chat you found, replace the example IDs with the actual chat and artifact IDs.

```json
{
  "targetSessionId": "conversation-example",
  "prompt": "Review revision 2 of the report.",
  "requestId": "review-report-2",
  "artifacts": [{ "artifactId": "report", "revision": 2 }]
}
```

- The server rechecks ownership, project and availability at submission. An existing chat keeps its own workspace, model and credentials. Tasks run in queue order. Resolve any pending action review before submitting.
- Optional `artifacts` require `share_artifact`. List 1 to 16 distinct versions created by the sending chat. Only the selected recipient receives those exact versions. Failed admission preserves prior shares.
- Only new chats accept `workspaceMode`. The default `inherit` uses the initiating chat’s current directory. The `isolated` mode copies its files to a new workspace under the same task and also requires `workspace_create`.

Omitting `repos` selects the current workspace’s ready repositories. Pass `[]` for an empty directory or list entries with `repositoryId` and optional `baseRef`, `branch` and `required` (default `true`). If `ready` is false, no task has started. [Recover the checkout](/en/guide/workspaces/#retry) and retry. Keep the same `requestId` and arguments on retry. Once the tool reserves a new workspace, changing the prompt or destination requires a new request ID, even while checkout is incomplete. Without a key, identical calls to the same tool in this chat count as retries. Use a fresh key to intentionally repeat a task.

The receipt includes `handoffId` and `status`. While the workspace is unavailable the status is `preparing`. After admission it is `queued`, with `taskId`, `workspaceKind`, `spaceId`, `ready: true` and `targetSessionId`. If the reply is lost, retry with the original arguments and request ID. Retries neither enqueue another task nor restore revoked shares. History and attachments stay in the source chat. Open the receiving chat to check progress. The sender continues without waiting for a reply.

## Artifacts and file delivery {#artifacts}

| Tool | What it does |
| --- | --- |
| `register_artifact(path, operation_id, name?)` | Registers a local file without sending a message. Returns `artifactId`, `revision`, `sizeBytes` and `sha256`. |
| `get_artifact(artifact_id, revision)` or `get_artifact(ref)` | Returns the absolute local `path`, `artifactId`, `revision`, `name`, `sizeBytes` and `sha256` for a specific revision. |
| `list_artifacts(q?, source?, limit?, cursor?)` | Search by file name or ID. Filter by current chat heads (`local`), direct grants (`shared`) or attached references (`referenced`). |
| `send_artifact(path, operation_id, name?, caption?)` | Registers a workspace file and attaches it to the current conversation. |
| `send_artifact(artifact_id, revision, operation_id, caption?)` | Attaches an existing revision without uploading it again. |

Choose one input form. When sending a workspace file, `report.md` and `./report.md` refer to the same file. An `artifact_id` requires a positive integer `revision` and excludes `path` and `name`. Use `list_artifacts` to look up the current revision. The attachment keeps the revision sent. Sending grants no other conversation access.

The grid and `list_artifacts` distinguish same-name files by ID and revision. One revision can have multiple sources. The tool lists references and their handles only with the `read_reference` grant. Without it, local and shared versions remain visible. This does not affect references in the web grid. The tool returns 24 items by default. Set `limit` to a number from 1 to 100. Read `items`, then pass `nextCursor` as `cursor` with the same filters until the response omits it.

Use the ID and positive revision number for local or directly shared files. For a reference alone, pass only the original `ref` returned by the list. A reference also requires `read_reference` and stays pinned to the selected revision after the source changes.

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
