---
title: Work in Solo
navTitle: Solo sessions
description: Open a persistent sandbox session, switch models or tools, inspect previews, and resume stopped environments.
section: use
order: 10
keywords: [Solo, chat, terminal, IDE, preview, switch model, restore, attachments]
---

![Animation: in a Solo session you send a message, the agent works in the sandbox, asks with cards, you check the preview and changes, and switch models next turn.](/assets/help/video/solo-en.mp4)

## Create a session {#create}

Choose **Solo** on the home page, select an agent, model, and any needed repositories, then send your first message. Sessions can also run without a repository. On a fresh installation, [create a model group](/en/guide/first-run/#model) first.

Each session uses a persistent sandbox workspace. Inspect the execution metadata and tool activity beside each reply to see which tool and model actually ran, and open the terminal, browser IDE, or app preview at any time to verify changes. Before an app appears in preview, the service must be listening inside the sandbox and registered as a preview; how it is exposed depends on your [gateway and preview settings](/en/help/gateway/#preview).

## Switch models and tools {#switch-model}

The model picker lists all model groups bound to the agent along with their primary and auxiliary models, defaulting to the default group's primary model. The active selection sets the coding tool, credential, and reasoning configuration for the turn.

An in-progress turn finishes with its original selection, and changes take effect on the next turn. When switching coding tools, Grasp preserves the working directory and uncommitted edits and hands over its saved conversation context; the new tool can paginate older turns via Grasp tools if needed. Changes requiring a different sandbox image or updated repository credentials prompt you to reopen the session.

## Open a terminal, preview, or IDE {#tools}

- **Terminal**: Run commands directly inside the sandbox to inspect files and processes.
- **Preview**: Open an application registered by the agent; proxy and subdomain behavior depend on [Gateway and previews](/en/help/gateway/#preview).
- **Local IDE**: Available once an administrator enables the SSH gateway and you register a public key; see [Local IDE](/en/help/local-ide/).
- **Attachments**: Drag or paste files into the composer (up to 50 MiB per file). Workflow chats and agent tests share the same attachment controls.

Type `@` to cite other sessions, GitHub issues, PRs, Discussions, or workspace artifacts (see [@ references](/en/guide/concepts/#references)), and click **Changes** at the top right to review diffs (see [Review workspace changes](/en/guide/concepts/#workspace-changes)).

## Chat commands {#commands}

Send these commands on their own line in the composer:

| Command | Effect |
| --- | --- |
| `/new` | Starts a fresh model context so subsequent turns no longer carry prior dialogue; earlier messages remain visible in the UI, and workspace files are untouched |
| `/compact` | Ask the coding tool to summarize the current session when supported. Other tools use a Grasp history excerpt |
| `/skill <name> [task]` | Activates the skill defined in `skills/<name>/SKILL.md` in the agent's workspace for this turn, with an optional task description |

Send `/new` and `/compact` individually without attachments, references, or annotations. External guest preview chats cannot reset context. `/new` starts a fresh context on the next turn.

Solo waits for the running task to finish before it handles `/compact`. An empty session or a pending `/new` shows **Nothing to compact**.

- **Native compaction** is available in compatible Codex, OpenCode, Claude Code, CodeBuddy and local Cursor SDK sessions. The tool may make a billable model call. Once you see **Context compacted**, continue in the same session. Select **Show details** to see the method and any before and after token counts the tool reported.
- **History excerpts** work with older sandboxes, tools without native support and sessions that need a fresh context. When you see **Context compacts next turn**, send your next message. Grasp includes selected earlier messages and shows **History excerpt used** after a successful turn. If the turn stops or fails, the excerpt stays pending.
- **After a disconnect**, Solo looks up the original operation. If you see **Compaction outcome unknown**, Solo will not resubmit the command. A failed or cancelled native operation does not schedule an excerpt.

Compaction changes what the coding tool sees next. The chat history stays available and workspace files are unaffected.

Unknown skill names return an error. Manage skills in [Agent Studio](/en/help/agent-studio/#files).

## Stop, restore, or close {#lifecycle}

Open the sandbox info panel in the session header to check the environment backend and status. Click **Stop** when stepping away to save workspace state and release your running slot, then **Resume** when ready. File archives and E2B snapshots preserve different state; see [Sandbox lifecycle](/en/help/sandbox-lifecycle/).

Closing a session permanently removes its sandbox and all recovery points, so commit or export important code first. If sandbox capacity is full, review which environments are stopped versus actively consuming slots before resuming a session.
