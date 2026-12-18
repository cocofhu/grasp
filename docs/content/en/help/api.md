---
title: Folder and chat endpoints
navTitle: Chat API
description: Prepare workspaces, review handoff proposals, verify message delivery and inspect Git changes in the Grasp client.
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
| `POST /folders/{folderId}/spaces/{spaceId}/retry` | Retry failed repositories while retaining prepared worktrees. |
| `POST /folders/{folderId}/spaces/{spaceId}/review` | Inspect the source, target and diff for one repository. |
| `POST /folders/{folderId}/spaces/{spaceId}/merge` | Verify the reviewed branches and commits, then merge one repository. |

Keep the same `requestId` when retrying the same creation request. Check repository readiness even after HTTP 200. Review again if either branch has advanced. See [Folders and child workspaces](/en/guide/workspaces/).

## Handoff and message delivery {#handoff}

These paths are relative to `/api/solo/sessions/{id}`. Use the source chat ID for proposals and the receiving chat ID when sending a message or checking its receipt.

1. Use `POST /proposals` to suggest a workspace or handoff. Use `GET /proposals` to list proposals for this chat.
2. After the user reviews a proposal, call `POST /proposals/{proposalId}/confirm` or cancel a pending proposal with `POST /proposals/{proposalId}/cancel`. Confirming a handoff prepares the destination chat. The message remains a draft.
3. When the user sends it, call `POST /turns` with a distinct `clientMessageId`. If disconnected, check `GET /receipts/{clientMessageId}` first. Keep the draft while delivery is uncertain to avoid duplicates.
4. Use `GET /artifacts` and `GET /preview` for the chat's own artifacts and preview. `GET /changes` shows files in its workspace. Other chats using that directory may have contributed changes.
