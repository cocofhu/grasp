---
title: Work on code with multiple agents
navTitle: Projects and workspaces
description: Choose a shared directory or separate Git worktrees, prepare several repositories, recover from setup errors and review each merge.
section: use
order: 12
keywords: [projects, workspaces, repositories, Git, worktrees, branches, side chats, merge, recovery]
---

## Choose where to work {#choose}

Suppose your storefront project contains a web client and an API. Whether a second agent can see the changes you just made depends on the working directory.

| Goal | Where to start |
| --- | --- |
| Review uncommitted changes without editing the original | Send a new request from the task page to copy its default workspace. |
| Work together on the same files | Select **New chat** from the chat icon in the main chat. Concurrent edits to the same file can overwrite each other. |
| Try a different API implementation and decide later whether to merge it | Create a workspace with just the API repository. It gets a separate branch and worktree. |

Chats in a project use one sandbox. Each task has a default workspace. The sidebar lists one main chat per workspace. Open its side chats from the chat bubble at the top right.

The IDE and new terminals opened from a chat’s Resources panel start in that chat’s workspace. A main chat and its side chats open the same worktrees. The original repositories stay in `/root/source`.

A workspace sets the agent’s starting directory. The agent can still access other directories and services inside the sandbox. Create another project for a separate environment. For a conversation without code, skip repository selection when creating a project.

In **New project**, turn on a repository to edit its branch. Turning it off keeps your branch choice in the form. Grasp checks out only the repositories you leave on. The form suggests each repository’s configured branch. Clear the branch when creating or retrying a checkout to use the remote HEAD. If a clone fails, correct the branch in the default workspace and retry, or exclude that repository. You can remove the last failed repository and continue with an empty project. Successful checkouts and local edits stay in place.

## Rename a project, task or workspace {#rename}

Open **Project → Settings** and choose **Rename** next to **Project name**. Enter the new name and select **Save** or press Enter. The project page and sidebar update together. Project links, workspace names and chat titles stay the same.

If the project changes while you edit, the dialog keeps your draft. Select **Retry** if the latest name could not be loaded. Check the current name before selecting **Save** again.

Open the task menu in the sidebar and choose **Rename**. Press Enter to save or Esc to cancel. You can also choose **View workspace** and then **Rename workspace**. To rename an isolated copy separately, open that copy in the workspace details first.

Only the project owner can rename projects and workspaces. Use 1 to 160 characters after trimming whitespace. Line breaks and null characters are invalid. A task shares its display name with its default workspace. Renaming a workspace leaves the project name unchanged. All existing Git branches and worktree paths stay in place.

## Prepare a workspace {#create}

The first message in **New request** creates a task with its own directory. The first chat uses this directory. Each additional chat started from the task page gets a copy of the task’s default workspace. To share files in a copy, create a side chat from that copy’s main chat.

You can also create a workspace manually to choose repositories and branches.

1. Open the project switcher, choose **View project**, then **New workspace**.
2. Name it, for example “Try a new checkout API”. Keep the ready repositories from the default workspace, change the selection or select none for an empty directory. The web form treats selected repositories as required. You can exclude a failed repository after creation.
3. Leave **New branch** empty to generate a name from the workspace name. If the name is taken, Grasp tries suffixes such as `-2` and `-3`. You can also specify a shared name such as `experiment/checkout` or override it per repository.
4. Check **Base branch or commit** for each repository. Leaving it blank tries local `main`, then `origin/main`, then the configured default branch and finally `origin/HEAD`. Enter a branch or commit explicitly if you need to build on an earlier workspace’s work.
5. Choose **Create**. If you selected repositories, you can chat when all required repositories and at least one repository overall are ready.

A new task starts from a Git commit. An isolated chat instead takes a snapshot of the working files. Each repository retains its current commit, staged changes, unstaged edits, deleted files and untracked files outside the ignore rules. Ordinary directories are copied too. Setup scripts do not run on the copy. If files change while copying, retry the complete snapshot.

If an untracked directory contains its own Git repository, Grasp stops the copy and shows its workspace-relative path, such as `web/sample`. Copy the drafts you want to share into an ordinary directory, then move the nested repository out of the workspace. If you want to exclude it, add the directory to the parent repository’s ignore rules. Check the file list and retry.

Creating a task from project settings sends no message. Authorized agents can [open side chats](/en/help/grasp-tool/#handoff) in the current directory. Users manage other workspaces in the web interface.

## Copy local files and run setup {#setup}

To copy selected ignored files, add a UTF-8 `.worktreeinclude` file to the repository in the project’s **default directory**. Use one literal relative path per line. A directory includes its contents. The following example includes local test data and a generated configuration file.

```text
test-data/local/
config/dev.local.json
```

Only regular files ignored by Git in both checkouts are copied. Existing files are preserved. Avoid secrets, absolute paths, `..`, `.git`, symbolic links, wildcards and negated patterns. Blank lines and lines starting with `#` are ignored. Keep the list within 64 KiB and 256 entries, with at most 1,024 files and 32 MiB of copied data. After directory expansion, the relative paths must fit in 512 KiB including one separator byte per path. Grasp counts bytes in the file system encoding.

For dependency installation, open **View project** or **View workspace**, find the repository, and save a trusted command such as `npm ci` under **Setup Script**. It applies to new worktrees of this repository in this project. Clear and save to disable it. A queued job keeps the script it had when it entered the queue. Keep secrets out of commands and logs.

After file copying, the script runs in the new worktree using Bash with `-e` and `pipefail`. `GRASP_REPO_ROOT` points to the default checkout and `GRASP_WORKTREE_ROOT` to the new worktree. Scripts can contain up to 8 KiB and run for up to four minutes. Waiting for the other repositories to finish checking out does not count toward this limit. The setup log shows the last 4 KiB of output. You can chat while setup runs or after a failure. Wait for it to finish before running dependent commands.

## Recover from a failed setup {#retry}

- **Branch name taken**. If the client is ready but the API checkout failed, change the API branch and choose **Retry failed repositories only**. The client worktree and its edits stay in place. Choose **Exclude** to drop a failed repository you no longer need. You cannot exclude the last repository.
- **Optional checkout failed**. Agents creating workspaces over MCP can set `required: false` on individual repositories. If all required checkouts are ready, continue in the successful repositories and fix the optional one later. If every checkout failed, recover at least one first.
- **Missing or ambiguous base**. Enter a commit ID or a full reference such as `refs/heads/main`. For clone failures, check the URL and credentials.
- **Connection lost during checkout**. Retry with the original base and branch to recover an existing checkout. If the server exited during checkout, you may need to wait until 16 minutes after checkout began. Changing the base or branch conflicts with a worktree that was already created. Create another workspace if you need a different starting point.
- **Rebase stopped on a conflict**. Restoring a workspace preserves the conflict on its original branch. Run `git status` in the affected worktree and finish the rebase before merging or deleting it.
- **Unsafe directory**. Preserve the files and inspect the Git links. After a restore, run `git worktree list`, `git branch --show-current` and `git status --short` in the affected repository to verify paths, branches and local changes.
- **Setup script or copy failed**. Check the log, the include file, and any files the script already created. Correct the issue and choose **Retry setup**. This repeats copying and runs the latest saved command in the existing worktree.
- **Connection lost during setup**. If the result is unknown, you may need to wait until seven minutes after the attempt started. Check the worktree before retrying. A running script blocks another setup in the same worktree.

## Review and merge one repository at a time {#merge}

1. Commit the changes to merge. Open **View workspace** on the source workspace and choose a ready destination containing the same repository in this project under **Merge into**.
2. Check the repository’s status. Clean up local changes on both sides. If a conflict is predicted, reconcile the branches and review again. A conflict check leaves both worktrees untouched.
3. Select **Review changes**. Check both branch names and commit IDs. The diff shows committed source changes since the common ancestor. The review includes changes to the commits referenced by existing submodules. If the diff is truncated, inspect it with `git diff --ignore-submodules=none TARGET...SOURCE` using the displayed commit IDs. The web client requires a complete review to enable merging.
4. Choose **Confirm merge** for this repository. Review again if either branch or commit changed. The merge updates the local target branch and may create a merge commit. Push separately when ready.

When the target uses sparse checkout, you can still view the diff. To merge, check available disk space and save any local edits. Run `git sparse-checkout disable` in the target repository to restore a full checkout, then review the diff again.

If a local path blocks the merge, check for a file or directory with the same name in the target, including files ignored by Git. Back it up and move it aside, then check again. An interrupted merge can leave new files and other local edits in the target. Run `git status --short --ignored` and save any work you need before retrying.

If Git encounters a conflict during the merge itself, run `git status` in the **target repository**. For a merge in progress, resolve conflicts, stage the files and run `git merge --continue`. To abandon the merge, check for others’ work in the target before using `git merge --abort`.

## Retain or delete a workspace {#remove}

Closing the last chat keeps its workspace. Reopen that chat to continue there. In task details you can remove a single isolated copy or review all copies before deleting a task.

**Delete workspace** removes the selected working directories and keeps Git branches. Wait for setup to finish. Commit or back up local work, including untracked files and files in ordinary directories. Grasp blocks deletion while local changes remain.

If linked services block deletion, the project owner can review them in the dialog. Select **Stop** for running services. Choose **Remove** and confirm for each linked service, including any that were already stopped. Then select **Delete workspace** again.

Review the workspaces, isolated copies and chats in the dialog. When you confirm, Grasp closes the listed chats and cancels their queued tasks. You can still read the chat history by default. Turn on **Permanently delete chats** to delete those chats and their messages irreversibly. If removal is interrupted, retry with the original choices.

During removal, Grasp moves the worktrees to `.grasp-spaces/.removing/<workspace ID>/` in the project and checks each repository again. If it finds changes, it tries to move the worktrees back. If another process has recreated the original path, stop writes, check the paths with `git worktree list`, and back up files in both locations before resolving the conflict.

After verification, each checkout moves to `.grasp-spaces/.retained/<workspace ID>/<repository directory>/` with a detached HEAD. A terminal already in that directory can still write to it, so Grasp keeps the checkout without automatic expiry.

Read-only chats keep the workspace change snapshots available. Grasp queues the archives for cleanup when the last retained chat is permanently deleted or when a workspace is removed without keeping any chats.

### Reclaim disk space from retained worktrees {#retained}

Retained worktrees use sandbox disk space and count toward workspace archives. Archives skip dependency and cache directories named `node_modules`, `.venv`, `__pycache__`, `.cache` or `.pnpm-store`. If a Git repository or worktree has one of these names, the archive preserves the checkout. Each compressed archive has a default limit of 4 GiB (`sandbox_backup.max_bytes`). A sandbox that relies on file backups cannot finish stopping if its archive exceeds the limit. Each sandbox keeps one successful restore point by default (`sandbox_backup.keep`). Changing that count does not remove retained worktrees.

Run this command in a sandbox terminal to list the disk usage in bytes and full path of each retained checkout. The command makes no changes. It uses `WORKSPACE_DIR`, defaulting to `/root/workspace` if unset.

```bash
/opt/grasp-runtime/current/scripts/retained-worktrees.py
```

Stop terminals, agents and background processes using the directory. Inspect and back up anything you want to keep, including ignored files. From another directory, run the following command with the workspace ID and repository directory name from the listing in place of the example ID and `web`.

```bash
/opt/grasp-runtime/current/scripts/retained-worktrees.py --remove 98199168-074e-43c8-a8e2-e0e32afdab09 web
```

Check the path and enter the full workspace ID again when prompted. The tool rechecks the checkout and runs `git worktree remove` for that checkout alone. It keeps branches and other repositories. It stops if it finds symbolic links, inconsistent Git registration, a commit unreachable from the original branch, local changes, untracked files or ignored files. Inspect and back up the affected content before proceeding.

## Permanently delete a project {#delete-project}

As the project owner, open **Project → Settings → Delete permanently**. Check the workspace, chat and recovery point counts. Select the project name to see member, repository and service counts. Deletion closes active chats and removes the project’s workspaces, messages, local files, services, previews and recovery points. Remote Git repositories stay intact.

If the sandbox is stopped or recovery failed, try **Wake sandbox** to check local changes. If the dialog offers **Delete directly without checking local changes**, turn it on only if you can discard the local data. Enter the exact project name to confirm. **Unpushed commits, local changes and recovery points will be lost permanently.** This option applies only to the entire project.

Other accounts’ private chats or active terminals, desktop sessions and background jobs can block deletion. Resolve the issues listed in the dialog, then select **Check again**.
