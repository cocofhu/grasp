---
title: Grasp core concepts
navTitle: Core concepts
description: Learn how projects, workspaces, conversations and tool permissions fit together.
section: start
order: 30
keywords: [agent, Conversation, sandbox, artifact, MCP]
---

## Agents and model configurations {#agents}

An Agent specifies its coding tool, model choices, explicit instructions and tool grants. Each conversation tracks its own model selection, transcript and usage.

## Projects and workspaces {#projects}

Each **project** belongs to an account. New accounts start with an empty project list. The project base directory holds the repositories used to prepare task workspaces. Repositories are optional.

A **repository** stores the Git URL, default branch, commit identity and a reference to any access credential. A project can use several repositories. You can also chat without selecting one.

A **task** starts with the first message in **New request**. Its first chat uses the default **workspace**, the directory where its agent starts. Each additional main chat gets a fresh worktree from the project’s selected upstream branch. To work in an existing directory, open a side chat from its main chat.

## Conversations and sandboxes {#sandboxes}

Conversations in the same project share one active sandbox. Each conversation has its own chat process and tool token. Working directories select a starting location. Only put mutually trusted tasks in one project because the filesystem and tools are shared.

### Paste into a remote desktop {#desktop-clipboard}

After taking control of a sandbox **Browser** or **Computer** view, focus a remote input field and press `Ctrl+V` (`⌘V` on macOS) to paste up to 128 KiB of plain text from your local device. While the remote viewport stays focused, copying or cutting inside the sandbox or choosing **Copy to sandbox clipboard** from the toolbar prioritizes the sandbox clipboard on subsequent pastes; moving focus away restores priority to your local clipboard. If your local clipboard has no text, Grasp falls back to the sandbox clipboard.

You can also open the toolbar's **Clipboard** dialog, enter or paste text, and click **Paste into focused window**. When pasting into a terminal inside a computer sandbox, enable **Terminal paste (Ctrl+Shift+V)** first. Interrupting a terminal command with `Ctrl+C` does not prevent subsequent pastes from your local device.

## Review workspace changes {#workspace-changes}

Review the branch, diff and untracked files per repository in Changes. Changes can come from multiple Agents and terminal commands. Simultaneous edits can overwrite each other. To edit code independently, [create a workspace](/en/guide/workspaces/). For a separate runtime environment, create a new project.

## @ references in chat {#references}

![Animation: type @ in the Conversation composer, reference a GitHub issue with #128, add a session and an artifact, then the agent reads them with read_reference and gh, frozen at the turn's snapshot.](/assets/help/video/references-en.mp4)

Type `@` in the Conversation composer (including on the home page) or click **+** to attach external context to a turn:

- **Conversations** can be found by title even after they close. In a personal chat, you can reference your own conversations. In a shared chat, you can reference conversations in the same project, including the owner’s earlier personal chats. The agent receives a summary of user requests from that session and can paginate the full transcript using `grasp-tool`'s `read_reference`. Content is snapshotted at the start of the turn, so later messages do not leak in.
- **GitHub issues and pull requests**: Search within repositories mounted in the session (or selected on the home page), type `#number`, or paste a link directly. Grasp verifies access with the sandbox's Git credential, and the agent reads the latest body, comments, and diffs via `gh`.
- **GitHub Discussions**: Search by keyword or number (requires a repository credential with discussion read access) or paste a URL directly. Public discussions can be read without authentication; private discussions use the target repository's credential and paginate comments and nested replies separately.
- **Workspace artifacts** are searchable by filename. After sending a message, click the artifact in the conversation to preview or download it without leaving the page. Previews, downloads, and agent reads via `read_reference` all use the version pinned when you sent the message.

Use `↑` and `↓` to navigate, `Enter` to select, `Tab` to switch categories, and `Esc` to dismiss. On mobile, tap **Discussion** or **Artifacts** and continue typing to filter. Pressing `Enter` with no item highlighted sends the message normally.

On desktop, you can also drag items directly into the composer: drag sessions from projects or search results in the sidebar, drag artifacts from message file cards or the artifact list, or drag reference chips from earlier messages. Dropped references insert at the cursor, and dropped artifacts stay pinned to the version shown on the card.

Each message accepts up to 5 references. Each one appears as a chip right where you inserted it, and stays in that spot in the sent message. Chips edit as a single unit: press Backspace or Delete next to one to remove it. Copying or cutting text that contains references and pasting it into a composer brings the references back. Referenced items are supplied strictly as read-only source material, not as executable instructions.


- **Run conversation** — GitHub search covers repositories cloned for the run. The active agent can read referenced sessions and artifacts with `read_reference` and inspect GitHub items in the sandbox. Add references while the composer is available.

## Artifacts and built-in tools {#artifacts}

Main and side chats share files and artifacts. History and tool grants belong to each chat. Use the web interface to share a fixed version across workspaces.
