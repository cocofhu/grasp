---
title: Notifications, artifacts, usage and audit
navTitle: Tracking and audit
description: Find recent chats and files, check reported tokens and estimated costs, and review audit records.
section: use
order: 55
keywords: [notifications, artifacts, usage, tokens, cost, pricing, audit, export]
---

## Notifications {#notifications}

Conversation notifications list your closed chats and chats that ended with an error. A chat can remain open after a reply. **Closed** includes manual closure and gives no indication of task success.

The bell shows your five most recent notifications. Open the list to filter by all, unread or read. Chats that ended before your account first loaded notifications start as read. **Mark all as read** covers every page. If you reopen a chat, you will receive another notification when it ends again.

## Artifacts {#artifacts}

Open Artifacts to find files by chat. New content under the same name creates a revision. Previously sent files keep their original revision, even when another chat uses the same directory and filename.

## Usage and cost {#usage}

Usage reports show recorded tokens by model and chat. A turn with no usage report can leave totals incomplete.

Admins can configure per-million-token pricing under Model pricing for input, output, cache reads, and cache writes. Costs are estimated at query time from active rates; models without configured rates are excluded from cost totals. Model names match strictly first, then case-insensitively.

## Audit log {#audit}

Settings → Audit lets you review operations by time, action and caller and export the records. To investigate a handoff, check calls to `workspace_create` and `agent_handoff`. Follow the link in the source chat to see progress and results in the receiving chat.
