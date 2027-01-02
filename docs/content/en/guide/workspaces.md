---
title: Work on code with multiple agents
navTitle: Projects and workspaces
description: Give each main chat its own Git worktree, share files with side chats and troubleshoot checkouts.
section: use
order: 12
keywords: [projects, workspaces, repositories, Git, worktrees, branches, side chats, Source, recovery]
---

## Choose where to work {#choose}

Suppose your storefront project contains a web client and an API. Whether a second agent can see the changes you just made depends on the working directory.

| Goal | Where to start |
| --- | --- |
| Start from the latest upstream commit | Open the task and send a message in a new main chat. Existing chats keep their local changes. |
| Work together on the same files | Select **New chat** from the chat icon in the main chat. Concurrent edits to the same file can overwrite each other. |
| Try another implementation in a single repository | Create a workspace, select just that repository and choose a new branch. |

Chats in a project use one sandbox. Each task has a default workspace. The sidebar lists one main chat per workspace. Open its side chats from the chat bubble at the top right.

The IDE and new terminals opened from a chat’s Resources panel start in that chat’s workspace. A main chat and its side chats open the same worktrees. The original repositories stay in `/root/source`.

A workspace sets the agent’s starting directory. The agent can still access other directories and services inside the sandbox. Create another project for a separate environment. For a conversation without code, skip repository selection when creating a project.

In **New project**, turn on a repository to edit its branch. Turning it off keeps your branch choice in the form. Grasp checks out only the repositories you leave on. The form suggests each repository’s configured branch. Clear the branch when creating or retrying a checkout to use the remote HEAD. If a clone fails, correct the branch in the default workspace and retry, or exclude that repository. You can remove the last failed repository and continue with an empty project. Successful checkouts and local edits stay in place.

## Rename a project, task or workspace {#rename}

Open **Project → Settings** and choose **Rename** next to **Project name**. Enter the new name and select **Save** or press Enter. The project page and sidebar update together. Project links, workspace names and chat titles stay the same.

If the project changes while you edit, the dialog keeps your draft. Select **Retry** if the latest name could not be loaded. Check the current name before selecting **Save** again.

Open the task menu in the sidebar and choose **Rename**. Press Enter to save or Esc to cancel. You can also choose **View workspace** and click the pencil beside the title. Rename a chat from its own menu.

Only the project owner can rename projects and workspaces. Use 1 to 160 characters after trimming whitespace. Line breaks and null characters are invalid. A task shares its display name with its default workspace. Renaming a workspace leaves the project name unchanged. All existing Git branches and worktree paths stay in place.

## Prepare a workspace {#create}

The first message in **New request** creates a task and its first worktree. Each additional main chat started from the task page gets a separate worktree for each selected repository. A side chat shares its main chat’s files. Reopening a chat uses its existing directory.

You can also create a workspace manually to choose repositories and branches.

1. Open the project switcher, choose **View project**, then **New workspace**.
2. Name it, for example “Try a new checkout API”. Keep the ready repositories from the default workspace, change the selection or select none for an empty directory. The web form treats selected repositories as required. You can exclude a failed repository after creation.
3. Leave **New branch** empty to generate a name from the workspace name. If the name is taken, Grasp tries suffixes such as `-2` and `-3`. You can also specify a shared name such as `experiment/checkout` or override it per repository.
4. Leave **Base branch or commit** blank to use the latest commit on the upstream branch selected for this project. For a specific starting point, enter a branch, tag or commit available in Source.
5. Choose **Create**. If you selected repositories, you can chat when all required repositories and at least one repository overall are ready.

For example, if you select `master`, Grasp fetches `origin/master` and fast-forwards the Source checkout before creating a worktree. If chat A starts at commit A and upstream advances to commit B, a new chat starts at B. Chat A keeps its branch, commits, index and files.

A new worktree starts clean. To share an in-progress edit or an untracked file, start a side chat in the same directory. You can configure setup for new worktrees below.

Creating a task from project settings sends no message. Authorized agents can [open side chats](/en/help/grasp-tool/#handoff) in the current directory. Users manage other workspaces in the web interface.

## Copy local files and run setup {#setup}

To copy selected ignored files, add a UTF-8 `.worktreeinclude` file to the repository in the project’s **default directory**. Use one literal relative path per line. A directory includes its contents. The following example includes local test data and a generated configuration file.

```text
test-data/local/
config/dev.local.json
```

Only regular files ignored by Git in both checkouts are copied. Existing files are preserved. Avoid secrets, absolute paths, `..`, `.git`, symbolic links, wildcards and negated patterns. Blank lines and lines starting with `#` are ignored. Keep the list within 64 KiB and 256 entries, with at most 1,024 files and 32 MiB of copied data. After directory expansion, the relative paths must fit in 512 KiB including one separator byte per path. Grasp counts bytes in the file system encoding.

Project owners can open **Project → Overview → Repositories**, select **Configure** beside the repository, and enter a trusted command such as `npm ci` under **Setup Script**. The command applies only to that repository in this project. It runs when a worktree is created or you manually retry a failed setup. Saving the script does not run it. Clear and save to disable it. A queued job keeps the script it had when it entered the queue. Keep secrets out of commands and logs.

After file copying, the script runs in the new worktree using Bash with `-e` and `pipefail`. `GRASP_REPO_ROOT` points to the default checkout and `GRASP_WORKTREE_ROOT` to the new worktree. Scripts can contain up to 8 KiB and run for up to four minutes. Waiting for the other repositories to finish checking out does not count toward this limit. The setup log shows the last 4 KiB of output. You can chat while setup runs or after a failure. Wait for it to finish before running dependent commands.

## Recover from a failed setup {#retry}

- **Source update failed**. Verify the branch, repository URL and network access. Check `git status` in Source. Save any local changes and check for local commits or diverging history. Grasp stops when a fast-forward is unsafe.
- **Branch name taken**. If the client is ready but the API checkout failed, change the API branch and choose **Retry failed repositories only**. The client worktree and its edits stay in place. Choose **Exclude** to drop a failed repository you no longer need. You cannot exclude the last repository.
- **Optional checkout failed**. Agents creating workspaces over MCP can set `required: false` on individual repositories. If all required checkouts are ready, continue in the successful repositories and fix the optional one later. If every checkout failed, recover at least one first.
- **Missing or ambiguous base**. Enter a commit ID or a full reference such as `refs/heads/main`. For clone failures, check the URL and credentials.
- **Connection lost during checkout**. Retry with the original base and branch to recover an existing checkout. If the server exited during checkout, you may need to wait until 16 minutes after checkout began. Changing the base or branch conflicts with a worktree that was already created. Create another workspace if you need a different starting point.
- **Rebase stopped on a conflict**. Run `git status` in the affected worktree and finish the rebase before removing it.
- **Unsafe directory**. Preserve the files and inspect the Git links. After a restore, run `git worktree list`, `git branch --show-current` and `git status --short` in the affected repository to verify paths, branches and local changes.
- **Setup script or copy failed**. Check the log, the include file, and any files the script already created. Correct the issue and choose **Retry setup**. This repeats copying and runs the latest saved command in the existing worktree.
- **Connection lost during setup**. If the result is unknown, you may need to wait until seven minutes after the attempt started. Check the worktree before retrying. A running script blocks another setup in the same worktree.

## Find a chat’s worktree {#checkout}

Choose **View workspace** from a task’s menu to see its workspaces by main chat title. Select a title to open the chat. Use **… → Copy workspace path** in that row for the directory relative to `/root/workspace`. When the sandbox is running and you have access to its Web IDE, use the folder icon to open the directory.

Choosing **View workspace** from a chat’s menu shows just that chat’s workspace. If setup fails, you can inspect the log and retry it here.

You can rename or switch local branches. Use `git branch --show-current` and `git rev-parse HEAD` in the worktree for its current branch and commit. Updating Source for another chat leaves the existing worktree alone.

## Retain or delete a workspace {#remove}

Closing the last chat keeps its workspace. Reopen that chat to continue there. Open **… → Delete workspace** in the row of an isolated workspace to remove it individually. Review all workspaces before deleting the task.

**Delete workspace** removes the selected working directories and keeps Git branches. Wait for setup to finish. Commit or back up local work, including untracked files and files in ordinary directories. Grasp blocks deletion while local changes remain.

If linked services block deletion, the project owner can review them in the dialog. Select **Stop** for running services. Choose **Remove** and confirm for each linked service, including any that were already stopped. Then select **Delete workspace** again.

Review the task, workspaces and chats listed in the dialog. When you confirm, Grasp closes the listed chats and cancels their queued tasks. You can still read the chat history by default. Turn on **Permanently delete chats** to delete those chats and their messages irreversibly. If removal is interrupted, retry with the original choices.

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
