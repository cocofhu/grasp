---
title: Grasp core concepts
navTitle: Core concepts
description: Understand agents, model groups, workflows, human gates, sandboxes, workspace diffs, and @ references.
section: start
order: 30
keywords: [FSM, agent, Solo, gate, sandbox, artifact, MCP]
---

## Agents and model groups {#agents}

An agent defines the instructions, capability boundaries, and tools for a task, while a model group selects the coding tool, authorization credential, and upstream model that execute it. An agent can bind multiple model groups or inherit workspace defaults. Git credentials are configured separately per repository. See [Model groups and agents](/en/help/agents-models/).

## Workflows, runs, and human gates {#workflows}

A workflow is a finite-state machine composed of nodes and conditional transitions, published in versioned releases before running. Each run persists its inputs, active node, transcripts, and structured artifacts. A human gate pauses execution until a reviewer makes a decision, then advances along the matching outlet edge. Run details, the inbox, and the artifact library keep the full audit trail visible.

## Solo and sandboxes {#sandboxes}

Solo is a persistent session mode designed for exploration, debugging, and ad-hoc work. Both Solo and workflow runs execute inside isolated sandboxes managed by `sandbox-gateway`, each providing a workspace directory, terminal, and optional browser IDE and [app preview](/en/help/preview/). The gateway selects the image or template, while Grasp handles requesting, reusing, and releasing environments. See [Solo sessions](/en/guide/solo/) and [Sandbox lifecycle](/en/help/sandbox-lifecycle/).

### Paste into a remote desktop {#desktop-clipboard}

After taking control of a sandbox **Browser** or **Computer** view, focus a remote input field and press `Ctrl+V` (`⌘V` on macOS) to paste up to 128 KiB of plain text from your local device. While the remote viewport stays focused, copying or cutting inside the sandbox or choosing **Copy to sandbox clipboard** from the toolbar prioritizes the sandbox clipboard on subsequent pastes; moving focus away restores priority to your local clipboard. If your local clipboard has no text, Grasp falls back to the sandbox clipboard.

You can also open the toolbar's **Clipboard** dialog, enter or paste text, and click **Paste into focused window**. When pasting into a terminal inside a computer sandbox, enable **Terminal paste (Ctrl+Shift+V)** first. Interrupting a terminal command with `Ctrl+C` does not prevent subsequent pastes from your local device.

## Review workspace changes {#workspace-changes}

![Animation: open Changes in Solo to see branches and line counts per repository, open a file for a highlighted diff, view only this turn, and switch to an archived workspace.](/assets/help/video/changes-en.mp4)

Open **Changes** in the top-right toolbar of a Solo session or workflow run to inspect the branch and cumulative line counts per repository, then select any repository to view file-by-file diffs. Cumulative counts compare against the initial checkout and include commits made during the session. After a workflow releases its sandbox, the latest archived workspace remains viewable. When multiple workspaces exist, use **Workspace** beside the file counts to switch between them.

**Turn changes** above the composer isolates files modified during the most recent turn. Diffs display syntax highlighting and line markers for recognized languages, support read-only source and rendered Markdown views, and show pre-deletion content for removed files.

## @ references in chat {#references}

![Animation: type @ in the Solo composer, reference a GitHub issue with #128, add a session and an artifact, then the agent reads them with read_reference and gh, frozen at the turn's snapshot.](/assets/help/video/references-en.mp4)

Type `@` in the Solo composer (including on the home page) or click **+** to attach external context to a turn:

- **Your other Solo sessions**: Search by title, including closed sessions. The agent receives a summary of user requests from that session and can paginate the full transcript using `grasp-tool`'s `read_reference`. Content is snapshotted at the start of the turn, so later messages do not leak in.
- **GitHub issues and pull requests**: Search within repositories mounted in the session (or selected on the home page), type `#number`, or paste a link directly. Grasp verifies access with the sandbox's Git credential, and the agent reads the latest body, comments, and diffs via `gh`.
- **GitHub Discussions**: Search by keyword or number (requires a repository credential with discussion read access) or paste a URL directly. Public discussions can be read without authentication; private discussions use the target repository's credential and paginate comments and nested replies separately.
- **Workspace artifacts**: Search by filename. Sending the message pins the artifact version so opening it from the transcript or reading/downloading via `read_reference` always resolves that pinned revision.
- **Agent credentials**: Search shared credentials and your own **Only me** credentials by name. The reference only tells the Agent which credential to use, with its type, usage note and how to take it, never a secret; the Agent puts it into the sandbox with `use_credential`. See [Agent credentials](/en/help/agent-credentials/#mention).

Use `↑` and `↓` to navigate, `Enter` to select, `Tab` to switch categories, and `Esc` to dismiss. On mobile, tap **Discussion** or **Artifacts** and continue typing to filter. Pressing `Enter` with no item highlighted sends the message normally.

On desktop, you can also drag items directly into the composer: drag sessions from the sidebar or session list, drag artifacts from message file cards or the artifact list, or drag reference chips from earlier messages. Dropped references insert at the cursor, and dropped artifacts stay pinned to the version shown on the card.

Each message accepts up to 5 references. Each one appears as a chip right where you inserted it, and stays in that spot in the sent message. Chips edit as a single unit: press Backspace or Delete next to one to remove it. Copying or cutting text that contains references and pasting it into a composer brings the references back. Referenced items are supplied strictly as read-only source material, not as executable instructions.

Workflows support the same reference picker:

- **Home page Workflow composer**: Select a workflow, then type `@` or use **+**. GitHub search scopes to the workflow's bound repositories; sessions and artifacts remain searchable even without bound repositories. You can launch a run with references alone (the first reference becomes the run title). Switching workflows or returning to Solo clears picked references while keeping your text.
- **Clarification, review, and gate hot-revision chats**: GitHub search scopes to the repositories cloned for that run. The active node's agent reads sessions and artifacts via `read_reference` and GitHub items inside the sandbox (re-selecting the target repository's credential when rereading discussions). Only shared credentials can be referenced, and the node needs the **Use credentials** capability to take them. References are unavailable when the node is finished, inactive, or locked, and are omitted on anonymous shared approval pages.

## Artifacts and built-in tools {#artifacts}

Artifacts are structured deliverables read and written by workflow nodes—such as requirement specs, plans, test reports, and attachments—that downstream steps can consume. Grasp exposes workflow, conversation, and artifact actions to agents through the built-in `grasp-tool` MCP server. [Built-in MCP tool catalog](/en/help/grasp-tool/)
