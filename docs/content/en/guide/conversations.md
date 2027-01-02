---
title: Work in Conversation
navTitle: Conversations
description: Open a persistent sandbox session, switch models or tools, inspect previews, and resume stopped environments.
section: use
order: 10
keywords: [Conversation, chat, terminal, IDE, preview, switch model, restore, attachments]
---

## Create a conversation {#create}

Select a project at the bottom of the sidebar and choose **New request**. Sending the first message creates a task and its default workspace. Repositories are optional. Draft text, attachments and references stay with each conversation.

In a shared chat, type `@` to reference another conversation in the same project, including a personal chat the owner started before enabling collaboration. Members can reuse a personal chat’s reference without opening the original chat. The assistant can read the referenced history and may quote it in the shared chat.

If a pasted or restored draft refers to a chat outside the project, the composer keeps your draft and identifies the unavailable reference before creating a workspace or chat. Remove the reference or use `@` to choose another chat, then send again.

## Select a model and collaborate in a side chat {#switch-model}

Expand a task with the arrow to see its main chats. The first chat uses the task’s default [workspace](/en/guide/workspaces/). Another main chat started from the task page gets a fresh checkout from the project’s selected upstream branch.

To work on the same files, click the chat icon at the top right of a main chat. Choose a chat in the card or select **New chat**, choose an agent and a model, and send the first message. The main toolbar provides sandbox information, resources and artifacts for both chats.

Drag the divider on wide screens. On a phone, use the back arrow to return to the main chat. Switching tabs or hiding the panel keeps drafts and running tasks intact.

A main chat with [side chat tools](/en/help/grasp-tool/#handoff) can create an empty chat, send a message and poll for results. Side chats can read published text from their parent.

After a disconnect the client checks the receipt by conversation and request ID. An accepted request executes once. When its status is unknown, keep the draft until delivery can be verified.

## Check an external action {#external-actions}

When a tool reports sending or publishing something and the connection drops, Grasp first reconnects to the original task and checks the result by call ID. If it finds no success or failure receipt, **Check the external action** appears in that chat. Refreshing keeps the hold in place. Other chats stay available.

Use the action type and call ID to check the external service, for example your sent mailbox. You can inspect the held messages. Sending and reordering are disabled until you decide.

- **Continue chat** runs the held messages in their original order. If the queue is empty, it restores the composer.
- **Cancel held messages** removes only the messages on this hold. Choose it if you need to rewrite the follow-up work.

Only the first accepted choice takes effect. Neither choice repeats or undoes the original action. A failed turn can still have sent a request successfully. Grasp can only detect external actions reported by the tool adapter. It cannot infer what an arbitrary script sent.

## Open a terminal, preview, or IDE {#tools}

- **Terminal**: Run commands directly inside the sandbox to inspect files and processes.
- **Preview**: Open an application registered by the agent; proxy and subdomain behavior depend on [Gateway and previews](/en/help/gateway/#preview).
- **Local IDE**: Available once an administrator enables the SSH gateway and you register a public key; see [Local IDE](/en/help/local-ide/).
- **Attachments**: Drag or paste files into the composer (up to 50 MiB per file).

Type `@` to cite other sessions, GitHub issues, PRs, Discussions, or workspace artifacts (see [@ references](/en/guide/concepts/#references)), and click **Changes** at the top right to review diffs (see [Review workspace changes](/en/guide/concepts/#workspace-changes)).

## Chat commands {#commands}

Send these commands on their own line in the composer:

| Command | Effect |
| --- | --- |
| `/new` | Starts a fresh model context so subsequent turns no longer carry prior dialogue; earlier messages remain visible in the UI, and workspace files are untouched |
| `/compact` | Compacts a long conversation in the current tool session when supported. Otherwise the next turn uses a history excerpt |
| `/skill <name> [task]` | Activates the skill defined in `skills/<name>/SKILL.md` in the agent's workspace for this turn, with an optional task description |

Send `/new` and `/compact` alone, without attachments, references or annotations. External guest preview chats cannot reset context. Manage skills in [Agent Studio](/en/help/agent-studio/#files). Unknown skill names return an error.

### Compact a long conversation

Send `/compact` manually. It runs in queue order and affects only this conversation. In a shared conversation, members see who requested it and can follow its progress in one entry. Earlier messages remain visible and workspace files stay intact.

- **Native compaction** keeps the existing session in Codex, OpenCode, Claude Code, CodeBuddy and local Cursor SDK versions that support summarization. The tool may call a model and incur charges. Expand the entry for the reported method (summary or trimming), context size and model usage. Missing counts are left out.
- **History excerpts** are used for Kimi Code, DeepSeek Harness, Trae, older runtimes or a session that cannot be reused. On the next turn, Grasp opens a fresh tool session with key instructions and recent messages. The excerpt is marked as applied once that turn succeeds. Only the latest pending excerpt is kept. A pending `/new` takes priority. Empty contexts skip compaction.
- **Recovery** follows the original operation after a disconnect. A failed, cancelled or unconfirmed request triggers neither another compaction nor an automatic excerpt. Continue the conversation or send `/new` to start fresh.

## Close, restart or delete a chat {#lifecycle}

Open **Sandbox info** in the upper right to view the workspace, close the chat or delete it. You can restart a closed chat.

- To delete a main chat, find the chat under its task in the sidebar. Open **⋯** on the chat row and select **Delete session**. The **Delete workspace** action on the task row affects workspace files.
- To delete a single side chat, open the chat picker in the upper right and select the trash icon beside its title. The main chat and other side chats stay intact. The **×** on a tab only hides that chat.

**Deleting a main chat permanently deletes all of its side chats and their messages.** Grasp cancels running and queued tasks in all affected chats before removing their histories together. Workspace files and chats in other workspaces stay in place. If a worker is still stopping, the histories remain available. Retry after it stops.

Closing affects only this conversation. Other chats, worktrees and branches stay in place. Keep-alive and wake apply to the shared project sandbox. Only E2B reclaims idle environments. With keep-alive off, it waits until the entire project reaches the idle timeout. Recovery verifies repositories and worktree links. If an identity or path differs, preserve the files and investigate the error.

After a workspace is deleted, retained conversations remain available as read-only history. See [Hide or delete a workspace](/en/guide/workspaces/#remove).
