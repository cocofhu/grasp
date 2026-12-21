---
title: Project, repository and chat endpoints
navTitle: Chat API
description: Prepare workspaces, track handoffs, verify message delivery and inspect Git changes in the Grasp client.
section: use
order: 25
keywords: [API, OpenAPI, projects, chats, message receipts, workspaces, handoff]
---

These endpoints serve the signed-in Grasp client. Requests use the current account's login session and the `/api` prefix. Keep session cookies, sandbox tokens and credentials private. See the [server OpenAPI definitions](https://github.com/cocofhu/grasp/tree/main/server/openapi) for request and response formats.

## Choose a workspace {#projects}

| Request | Purpose |
| --- | --- |
| `GET /repositories` | List Git repositories available to projects and workspaces. |
| `POST /repositories` | Register a repository with `name` and `repoUrl`. Include `credentialId` if authentication is required. |
| `GET /projects` | List this account’s projects and workspaces, newest project first. New accounts receive an empty list. |
| `POST /projects` | Create a project and its default workspace. Repositories are optional. |
| `POST /projects/{projectId}/spaces` | Prepare a child workspace. Check each repository and the `ready` flag. |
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

The response’s `id` is the new `projectId`. Its `defaultSpaceId` is the `spaceId` of the default workspace. Use these two values when opening a chat there.

The following paths are relative to `/api/projects/{projectId}/spaces/{spaceId}`.

| Request | Purpose |
| --- | --- |
| `POST /retry` | Send `{}` for all failures, `repos` to retry selected failures or `exclude` to remove failed repository IDs. The default workspace accepts a branch correction or removal of all failed checkouts. Only child workspaces accept `baseRef`. Omit unchanged fields. An empty `branch` selects the remote default for the root or automatic branch naming for a child. Previously prepared worktrees stay intact. |
| `POST /setup` | Retry failed setup for a child checkout using its `repositoryId`. Running and successful jobs are left alone. |
| `POST /review` | Send `repositoryId` and `targetId`. Use `summaryOnly: true` for status, then request the full diff for review. |
| `POST /merge` | Supply the same `repositoryId`, `targetId` and the reviewed `branch`, `targetBranch`, `headSha` and `targetSha` to merge one repository locally. |
| `PATCH /visibility` | Set `hidden` to hide a child workspace or show it again. |
| `GET /removal-preview` | List all chats for the current workspace and descendants. Use each chat’s `spaceId` to review the removal scope. |
| `POST /delete` | Remove worktrees and keep branches. By default, direct children move to the project root and chats become read-only. Opt in separately to `deleteChildren` and `deleteSessions`. |

With `deleteChildren: true`, include the current workspace ID and every descendant ID in `expectedSpaceIds`. With `deleteSessions: true`, list all affected chat IDs in `expectedSessionIds`. Send `[]` to confirm there are no chats. A missing confirmation list or a changed selection returns HTTP 409. Review the scope again before retrying.

Keep the same `requestId` when retrying a creation request. HTTP 200 can include individual checkout failures. A ready workspace may still have failed optional repositories or a setup script in progress. Review again if either branch or commit has changed. See [Projects and child workspaces](/en/guide/workspaces/).

## Handoff and message delivery {#handoff}

`POST /api/conversations` requires `projectId` and `agentName`. Omit `spaceId` to open an empty chat in the project’s default workspace. An authorized [MCP handoff](/en/help/grasp-tool/#handoff) opens a separate chat and queues its first message automatically. The following paths use the receiving chat’s ID and are relative to `/api/conversations/{id}`.

1. Every `POST /turns` request requires a UUID in `clientMessageId`, including inline steering. Use a new ID for each message and reuse the original ID and content when retrying. The queue returns a server-assigned `userMsgId` and the pending count `waiting`. After disconnection, check `GET /receipts/{clientMessageId}` first and keep the draft while delivery is uncertain.
2. `GET /messages` returns `messages` in chronological order and a `hasMore` flag. The default page contains up to 20 messages, with a maximum limit of 100. If `hasMore` is true, pass the first message ID as `cursor` to fetch earlier messages.
3. Use `GET /artifacts` and `GET /preview` for the chat's own artifacts and preview. `GET /changes` shows files in its workspace. Other chats using that directory may have contributed changes.

## Chats and sandboxes {#lifecycle}

`POST /api/conversations/{id}/close` closes just that chat. Use `POST /api/conversations/{id}/restart` to restart a closed or failed chat in its original workspace. To stop a task, use `POST /api/conversations/{id}/turns/cancel`.

Chats in a project share a `sandboxId`. Send `{"keepAlive":true}` to `PUT /api/sandboxes/{sandboxId}/keep-alive` to prevent automatic idle reclamation. Explicit stop and wake requests use `POST /api/sandboxes/{sandboxId}/stop` and `POST /api/sandboxes/{sandboxId}/wake`. These actions affect the whole project.
