---
title: Folder and chat endpoints
navTitle: Chat API
description: Prepare workspaces, track handoffs, verify message delivery and inspect Git changes in the Grasp client.
section: use
order: 25
keywords: [API, OpenAPI, folders, chats, message receipts, workspaces, handoff]
---

These endpoints serve the signed-in Grasp client. Requests use the current account's login session and the `/api` prefix. Keep session cookies, sandbox tokens and credentials private. See the [server OpenAPI definitions](https://github.com/cocofhu/grasp/tree/main/server/openapi) for request and response formats.

## Choose a workspace {#folders}

| Request | Purpose |
| --- | --- |
| `GET /folders` | List this account's folders, personal space and workspaces without starting a sandbox. |
| `POST /folders` | Create a folder and its default workspace. Repositories are optional. |
| `POST /folders/{folderId}/spaces` | Prepare a child workspace. Check each repository and the `ready` flag. |
| `PATCH /folders/{folderId}/setup` | Set the `script` for a `projectId` in this folder. An empty script disables future runs. |

The following paths are relative to `/api/folders/{folderId}/spaces/{spaceId}`.

| Request | Purpose |
| --- | --- |
| `POST /retry` | Send `{}` for all failures, `repos` to retry selected failures or `exclude` to remove failed project IDs. Already prepared worktrees stay intact. |
| `POST /setup` | Retry failed setup for a child checkout using its `projectId`. Running and successful jobs are left alone. |
| `POST /review` | Send `projectId` and `targetId`. Use `summaryOnly: true` for status, then request the full diff for review. |
| `POST /merge` | Supply the same pair and the reviewed `branch`, `targetBranch`, `headSha` and `targetSha` to merge one repository locally. |
| `PATCH /visibility` | Set `hidden` to hide a child workspace or show it again. |
| `GET /removal-preview` | List all chats for the current workspace and descendants. Supply the reviewed `expectedSpaceIds` on deletion and the selected workspaces’ `expectedSessionIds` for permanent chat removal to reject stale previews. |
| `POST /delete` | Remove worktrees and keep branches. By default, direct children move to the folder root and chats become read-only. Opt in separately to `deleteChildren` and `deleteSessions`. |

Keep the same `requestId` when retrying a creation request. HTTP 200 can include individual checkout failures. A ready workspace may still have failed optional repositories or a setup script in progress. Review again if either branch or commit has changed. See [Folders and child workspaces](/en/guide/workspaces/).

## Handoff and message delivery {#handoff}

`POST /api/solo/sessions` opens an empty chat. An authorized [MCP handoff](/en/help/grasp-tool/#handoff) opens a separate chat and queues its first message automatically. The following paths use the receiving chat’s ID and are relative to `/api/solo/sessions/{id}`.

1. For each message the user sends, call `POST /turns` with a distinct `clientMessageId`. After disconnection, check `GET /receipts/{clientMessageId}` first and keep the draft while delivery is uncertain.
2. Use `GET /artifacts` and `GET /preview` for the chat's own artifacts and preview. `GET /changes` shows files in its workspace. Other chats using that directory may have contributed changes.
