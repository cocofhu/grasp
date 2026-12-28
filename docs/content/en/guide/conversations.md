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

## Select a model or hand off a task {#switch-model}

Select a task name to start a chat in that task. Use the arrow to expand or collapse its chats. Each chat can use a different model. Chats share the task’s default workspace unless you choose [Isolated workspace](/en/guide/workspaces/) before sending the first message.

An authorized agent can use [`agent_handoff`](/en/help/grasp-tool/#handoff) to queue a task in another eligible chat or start a new chat by agent name. The sender can explicitly share selected artifact versions. History and attachments stay in the original chat. Choose **Open conversation** in the notification or select the recipient’s chat from **Sandbox info** in the original chat. There you can follow progress, stop the task or continue the conversation. Closing the original chat leaves the recipient running.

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
| `/compact` | Compacts context by restarting the coding tool's session on the next turn with a concise platform-generated excerpt, useful when long threads degrade model recall |
| `/skill <name> [task]` | Activates the skill defined in `skills/<name>/SKILL.md` in the agent's workspace for this turn, with an optional task description |

Send `/new` and `/compact` by themselves without attachments, references, or annotations. They apply at the start of the next turn and stay marked pending until that turn succeeds. External guest preview chats cannot reset context. Unknown skill names return an error; manage skills in [Agent Studio](/en/help/agent-studio/#files).

## Close or restart a chat {#lifecycle}

Open **Sandbox info** in the upper right to view the workspace or close the chat. Once the chat is closed, you can restart or delete it.

Closing affects only this conversation. Other chats, worktrees and branches stay in place. Keep-alive and wake apply to the shared project sandbox. Only E2B reclaims idle environments. With keep-alive off, it waits until the entire project reaches the idle timeout. Recovery verifies repositories and worktree links. If an identity or path differs, preserve the files and investigate the error.

After a workspace is deleted, retained conversations remain available as read-only history. See [Hide or delete a workspace](/en/guide/workspaces/#remove).
