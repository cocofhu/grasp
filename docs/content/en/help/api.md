---
title: Project, repository and chat endpoints
navTitle: Chat API
description: Prepare workspaces, manage side chats, verify message delivery and inspect Git changes in the Grasp client.
section: use
order: 25
keywords: [API, OpenAPI, projects, chats, message receipts, workspaces, side chats]
---

These endpoints serve the signed-in Grasp client. Requests use the current account's login session and the `/api` prefix. Keep session cookies, sandbox tokens and credentials private. See the [server OpenAPI definitions](https://github.com/cocofhu/grasp/tree/main/plugins/http/openapi) for request and response formats.

## Choose a workspace {#projects}

| Request | Purpose |
| --- | --- |
| `GET /repositories` | List Git repositories available to projects and workspaces. |
| `POST /repositories` | Register a repository with `name` and `repoUrl`. Include `credentialId` if authentication is required. |
| `GET /projects` | List this account’s projects and workspaces, newest project first. New accounts receive an empty list. |
| `POST /projects` | Create a project and its default workspace. Repositories are optional. |
| `PATCH /projects/{projectId}` | As the owner, send `name` and the current project `revision` to rename the project. On 409, fetch the project list and review the latest name before retrying. |
| `POST /projects/{projectId}/spaces` | Create a task and its default workspace. Check the returned `taskId`, `id` and `ready`. |
| `PATCH /projects/{projectId}/icon` | Update the project icon with `type`, `name` and `color`. Use `preset`, `icon` or `image`. Images are PNG data URLs up to 128 × 128. |
| `PATCH /projects/{projectId}/setup` | Use `repositoryId` to select a repository in this project and set its initialization `script`. An empty script disables future runs. |

To select a repository for a new project, call `GET /api/repositories` and use the selected repository’s `id` as `repositoryId` in `repos`. This example shows the request body for `POST /api/projects`. Substitute the real repository ID and generate a fresh `requestId` for each new project.

```json
{
  "requestId": "b961114a-3df6-452a-9363-0b56310c0e09",
  "name": "Storefront",
  "repos": [
    { "repositoryId": "31cf4220-7f66-4f92-9062-c96d9a86f59d", "branch": "main" }
  ]
}
```

The response contains a project `id` and the `defaultSpaceId` of its base directory. The first message for a new task uses a newly created task workspace.

The following paths are relative to `/api/projects/{projectId}/spaces/{spaceId}`.

| Request | Purpose |
| --- | --- |
| `POST /retry` | Send `{}` for all failures, `repos` to retry selected failures or `exclude` to remove failed repository IDs. The default workspace accepts a branch correction or removal of all failed checkouts. Only non-default workspaces accept `baseRef`. Omit unchanged fields. An empty `branch` selects the remote default for the root or automatic branch naming for other workspaces. Previously prepared worktrees stay intact. |
| `POST /setup` | Retry failed setup for a worktree checkout using its `repositoryId`. Running and successful jobs are left alone. |
| `POST /review` | Send `repositoryId` and `targetId`. Use `summaryOnly: true` for status, then request the full diff for review. |
| `POST /merge` | Supply the same `repositoryId`, `targetId` and the reviewed `branch`, `targetBranch`, `headSha` and `targetSha` to merge one repository locally. |
| `GET /removal-preview` | Inspect chats in the task or the selected isolated workspace. |
| `POST /delete` | Remove a workspace and retain its Git branches. Set `deleteTask` to confirm removal of a task with all its workspaces. |

For `deleteTask: true`, send all workspace IDs in `expectedSpaceIds`. Chats become read-only unless `deleteSessions: true` is confirmed with `expectedSessionIds`. Review the selection again after HTTP 409.

Keep the same `requestId` when retrying a creation request. HTTP 200 can include individual checkout failures. A ready workspace may still have failed optional repositories or a setup script in progress. Review again if either branch or commit has changed. See [Projects and workspaces](/en/guide/workspaces/).

## Side chats and message delivery {#handoff}

`POST /api/conversations` takes `projectId` and `agentName`. Send a task’s default `spaceId` and `workspaceMode` to share it (`inherit`) or take an independent snapshot (`isolated`). Use `taskId` to group chats, `spaceId` to identify shared files and `workspaceKind` to label isolated copies.

1. Every `POST /turns` request requires a UUID in `clientMessageId`, including inline steering. Use a new ID for each message and reuse the original ID and content when retrying. The queue returns a server-assigned `userMsgId` and the pending count `waiting`. After disconnection, check `GET /receipts/{clientMessageId}` first and keep the draft while delivery is uncertain.
2. `GET /messages` returns `messages` in chronological order and a `hasMore` flag. The default page contains up to 20 messages, with a maximum limit of 100. If `hasMore` is true, pass the first message ID as `cursor` to fetch earlier messages.
3. Use `GET /artifacts` and `GET /preview` for the chat's own artifacts and preview. `GET /changes` shows files in its workspace. Other chats using that directory may have contributed changes.

## Chats and sandboxes {#lifecycle}

Supply a nonempty `title` when creating a main or side chat to give it a fixed name. Otherwise, when the first text message starts running, Grasp uses its first sentence, up to 60 characters. For `/skill`, only the text after the skill name counts. An attachment or command without text keeps the default name. Grasp adopts the first usable name in event order, skipping placeholders and echoes of the first sentence. A manual rename stops automatic updates. Grasp makes no extra model request for a title.

`POST /api/conversations/{id}/close` closes just that chat. Use `POST /api/conversations/{id}/restart` to restart a closed or failed chat in its original workspace.

Chats in a project share a `sandboxId`. Send `{"keepAlive":true}` to `PUT /api/sandboxes/{sandboxId}/keep-alive` to prevent automatic idle reclamation. Explicit stop and wake requests use `POST /api/sandboxes/{sandboxId}/stop` and `POST /api/sandboxes/{sandboxId}/wake`. These actions affect the whole project.

### Stop a specific turn {#stop-turn}

Send `POST /api/conversations/{id}/turns/cancel` or, in the preview, `POST /embed-api/conversations/{sessionId}/turns/cancel` with a body like this one.

```json
{"turnId":"7e3d60b0-1bc3-4c6a-b212-091e33fc4131","controlId":"f5cdceb5-063c-4842-8551-68aeecf64c73"}
```

- Use the selected turn’s `userMsgId` as `turnId`. Generate a lowercase UUID for each new stop as `controlId`. Keep both values when retrying or switching transports, even after the next turn starts.
- On the browser WebSocket, add `"type":"cancel"` to the same fields. Only the sender receives the `cancel_ack` frame. It carries the HTTP success fields outside the message sequence. Rejection closes the socket with code 1013.
- Success returns `ok`, both IDs and the original `state`. An `active` result acknowledges the request. Check the turn record for the final status. A finished turn returns `succeeded`, `stopped` or `failed`. Retries return the original decision after checking access again.
- HTTP returns 400 for missing IDs, 404 for an unknown turn, and 409 for a waiting turn or a control ID bound to another turn. Stopping preserves all queued messages in order. Withdraw one with `DELETE /api/conversations/{id}/queue/{turnId}`. An unresolved external action still requires the owner to decide whether to continue or discard the frozen queue.
