---
title: Work on code with multiple agents
navTitle: Folders and child workspaces
description: Choose a shared directory or separate Git worktrees, prepare several repositories, recover from setup errors and review each merge.
section: use
order: 12
keywords: [folders, workspaces, repositories, Git, worktrees, branches, handoff, merge, recovery]
---

## Choose where to work {#choose}

Suppose your storefront folder contains a web client and an API. Whether a second agent can see the changes you just made depends on the working directory.

| Goal | Where to start |
| --- | --- |
| Review uncommitted changes to the client | Open another chat in the current workspace. Both agents use the same files. |
| Continue working on a prepared branch | Choose an existing workspace to keep its branch and local edits. |
| Try a different API implementation and decide later whether to merge it | Create a child workspace with just the API repository. It gets a separate branch and worktree. |

Each folder uses one sandbox. Chats keep their own messages, models and tool permissions. **Agents working in the same directory can edit the same file at the same time.** If you only want a review, state that in the request. Use separate worktrees when agents need to edit the same lines independently.

A workspace sets the starting directory. A child workspace can still access other directories and services inside the sandbox. Create another folder for a separate environment. For a conversation without code, choose Personal space and skip repository selection.

## Prepare a child workspace {#create}

1. Open **More actions** on a folder or existing child workspace and choose **New child workspace**.
2. Name the workspace, for example “Try a new checkout API”. The parent repositories are selected by default. Remove any you do not need or add others.
3. Enter a shared branch name such as `experiment/checkout`. Override the name in any repository that already has that branch.
4. Review **Base branch or commit** for each repository. Leave it blank to start from the current parent commit or, for an added repository, its default branch. You can also enter a branch or commit available in that repository.
5. Choose **Create** and check each result. Start a chat once all repositories are ready.

A new worktree checks out committed files only. Staged changes, unstaged edits and untracked files stay in the original directory. Ignored local secrets, configuration and installed dependencies stay there too. The workspace view shows a summary of skipped changes. If the list is truncated, run `git status --short` in the original repository.

To pass a task to another agent, choose **Hand off to another agent** in the chat. Check the workspace, agent, tool permissions and handoff notes before opening the draft. Creating a directory sends no message. The receiving agent starts work after you send the draft.

## Recover from a failed setup {#retry}

Suppose the client is ready but the API branch name is taken. Change the API branch name and choose **Retry failed repositories only**. The existing client worktree and its local edits stay in place. You can start a chat there once every repository is ready.

- **Missing base**. Check that the repository has the selected branch or commit. Try a specific commit ID.
- **Clone failed**. Check the repository URL and credentials before retrying.
- **Unsafe directory**. Inspect the original directory and its Git links first. After restoring a sandbox, run `git worktree list`, `git branch --show-current` and `git status --short` in the affected repository to verify paths, branches and local edits. Keep the original directory intact.

## Review and merge one repository at a time {#merge}

1. Review and commit the changes you want to merge in each child repository. Check that both the source and destination working trees are clean.
2. Open **View workspace** on the child workspace. Under **Merge into**, choose another workspace in the same folder that has the same repository. Select **Review changes**.
3. Check both branch names and commit IDs. The diff shows source changes since the common ancestor. For a truncated diff, run `git diff TARGET...SOURCE` in the repository, replacing both placeholders with the commit IDs.
4. Choose **Confirm merge** for that repository. Review again if either branch or commit has changed.

The merge updates the local target branch. Git may create a merge commit. Grasp does not push automatically. On conflict, both branches and worktrees are retained. Run `git status` in the **target repository**, resolve the conflicts and stage the resolved files, then run `git merge --continue`. To abandon the merge, first check for work that others may have added to the target directory, then run `git merge --abort`.

You can keep using the child workspace after merging. This release offers no workspace deletion action.
