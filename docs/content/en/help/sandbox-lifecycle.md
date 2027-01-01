---
title: Save, reclaim, and restore sandboxes
navTitle: Sandbox lifecycle
description: Compare idle reclaim, stop, restore, capacity, and cleanup behavior across Docker, Kubernetes, and E2B backends.
section: deploy
order: 40
keywords: [reclaim, restore, E2B, snapshot, Docker, Kubernetes, backup, sandbox_backup]
---

Each project has one sandbox shared by its workspaces and chats. The idle timeout in Settings → General applies to E2B only and defaults to **6 hours (360 minutes)**. Docker and Kubernetes sandboxes stay up while idle. The global capacity limit spans all backends and defaults to **15 sandboxes**.

Projects have no fixed chat count limit. Each chat has its own idle timer. After **10 minutes** of continuous inactivity by default, Grasp stops the chat process if it can safely restore the conversation. Your history and project files stay available. Sending another message resumes the chat. Running tasks, pending approvals and undelivered results keep the process alive. Other chats and the project sandbox keep running independently.

The monitor cards show the latest sample. If a replacement sandbox has no disk reading, the disk card shows “—”. Older readings remain in the chart and statistics for the selected time range.

On Docker, the Gateway must rule out external mounts and the Runner must verify a dedicated tmpfs at the workspace before reporting disk usage. Shared volumes, host directories, Kubernetes PVC subdirectories and unverified mounts omit disk readings. E2B reports the guest filesystem containing the workspace.

![Animation: Docker / Kubernetes save an archive and delete the container on stop, then rebuild and restore; E2B pauses with a snapshot on idle expiry and resumes with memory.](/assets/help/video/lifecycle-en.mp4)

| Behavior | Docker | Kubernetes | E2B |
| --- | --- | --- | --- |
| Idle expiry | The project container keeps running | Same | Countdown starts once a model turn completes with an empty queue; regular terminal sessions, background processes, and web views do not reset it. An active local IDE over the Grasp SSH gateway pauses the timer. Native snapshot pause triggers on expiry |
| Stop environment | Save and verify a workspace archive, then delete the container | Save and verify a workspace archive, then delete Deployment, Pods, PVC, and dedicated resources | Native snapshot pause; when keeping multiple recovery points, saves an independent snapshot and releases the guest without duplicate file archives |
| Next use | Recreate environment, restore newest successful archive, reconnect | Same | Restore newest successful snapshot and reconnect |
| Periodic backup while running | None | None | None |
| Close one chat | Keep workspace files and other chats | Same | Same |

File archives preserve the workspace while excluding regenerable directories (`node_modules`, `.venv`, `__pycache__`, `.cache`, and `.pnpm-store`). Docker and Kubernetes restores do not preserve process memory or temporary files outside the workspace; E2B preserves process memory, though open TCP connections and in-flight external requests must reconnect. Host bind mounts are not removed with Docker sandboxes; physical volume deletion on Kubernetes follows the configured StorageClass and CSI reclaim policies.

After Docker or Kubernetes rebuilds a sandbox from a file archive, Grasp sends the assistant a bounded excerpt of recent messages and user instructions from the current context of each chat when you next use it. If the turn fails, the next attempt includes the excerpt again. Messages from before `/new` stay excluded. Ordinary reconnects and native E2B snapshot restores skip this step.

## When a shared sandbox can stop {#active-work}

Only E2B suspends automatically. The countdown starts when a model turn finishes and the queue empties, or when a new sandbox becomes ready. The database preserves the timer across restarts. A local IDE connected through the [SSH gateway](/en/help/local-ide/) defers automatic suspension and starts a full interval on the last disconnect. Background services, page views, WebSocket heartbeats and idle built-in MCPs leave the timer unchanged. E2B can preserve background processes in its snapshot.

Manual pause, bulk cleanup and automatic suspension check all chats in the project. The sandbox stays running while a reply is being saved or awaits Worker confirmation, a permission request or external action needs a decision, or a workspace write is in progress. Closing the chat page leaves these protections in place. Resolve outstanding decisions before retrying.

Exit the built-in terminal and release desktop input control before pausing. Viewing the desktop alone does not prevent suspension. Once interaction ends, an otherwise idle sandbox past its deadline can suspend on the next scan. Before release, the Server checks the Runner again through the pool’s Gateway. If it cannot determine activity, it keeps the sandbox running.

Closing a chat releases its process. The sandbox info panel still shows the state of the shared project sandbox. Open a running chat to connect via Web IDE or SSH.

Project owners can change **Keep sandbox running** for E2B under **Project → Settings**, even after closing all chats. Select **Auto-pause** in the chat’s sandbox info panel to open the current project’s settings. When enabled, the shared sandbox stays active while idle and occupies a capacity slot. Changing the setting does not wake a paused sandbox.

Stopping a reply affects only the turn selected when you pressed Stop. Even if you retry later, subsequent messages keep their original order. Manually stopping the environment affects every chat in the project. Check for active or queued work first. An E2B sandbox can become idle while a user is reviewing a draft.

Before stopping a Docker or Kubernetes environment, save your files, disconnect any local IDE using the Grasp SSH gateway, and pause writes from terminals and background jobs. The sandbox stays running while an SSH connection is open. Grasp also compares paths and file metadata before and after creating the archive. If it detects a change, it keeps the sandbox running. Retry after writes finish to create a fresh archive.

After recovery, check each repository’s worktree, branch and files. If validation fails, preserve the directory and inspect its Git links before making changes. See [Workspace recovery](/en/guide/workspaces/#retry).

## E2B idle memory return {#memory-trim}

Files read inside an E2B microVM remain cached in its guest page cache while free memory fragments over time, preventing the host hugepage pool from reclaiming memory and potentially causing new sandbox launches to fail. Ten minutes after a model turn ends, Grasp flushes disk writes, drops guest file cache, and compacts memory so contiguous blocks return to the host. While the sandbox stays idle, Grasp rechecks every 30 minutes and trims only when cached pages exceed `1 GiB`—including sandboxes marked **Never auto-reclaim**. No data is lost and no process is interrupted; only the first subsequent build or large project scan reads from disk again. Docker and Kubernetes containers share the host kernel and do not run memory trimming.

```yaml
sandbox:
  idle_ttl_minutes: 360
  memory_trim_idle_minutes: 10 # negative disables
  memory_trim_interval_minutes: 30
  memory_trim_min_cache_mb: 1024
  max_sandboxes: 15
sandbox_backup:
  keep: 1
```

## Recovery points and failure handling {#restore-points}

`sandbox_backup.keep` controls the number of successful recovery points retained for both file archives and E2B snapshots (default `1`, accepts any positive integer). Older recovery points are pruned only after a new save succeeds. Restore always selects the latest successful recovery point without a manual version picker and never silently falls back if the newest archive is corrupt. File archives use [S3-compatible storage](/en/help/storage/#s3).

With `keep: 1`, E2B uses native pause and resume. Larger counts commit independent snapshots via the official E2B snapshot API, release the source guest afterwards, and prune older checkpoints once the new save succeeds. Restore prefers the paused guest and falls back to launching from the latest committed snapshot only when the guest is confirmed absent (the provider guest ID changes while the Grasp sandbox identity remains stable). Retaining multiple points increases storage consumption and save duration without adding periodic backups while running.

If archiving or verification fails, the live workload is left intact. E2B saves follow the provider's standard pause/snapshot durability contract: failed saves never prune prior points, while underlying storage health and physical GC remain the provider's responsibility and unsaved memory is not guaranteed across host power loss.

Failed deletions persist retry intent and retry asynchronously. Because E2B snapshots can share ancestor layers, layers referenced by active snapshots, templates, or live guests are not immediately deleted—so `keep: 1` does not imply a single physical file on disk. Once a VM is confirmed released, it frees its concurrency slot immediately while remaining disk reclamation is tracked in the background.

## Upgrades and operations {#upgrade}

Configure the keys above in YAML or Settings → General (saved UI values override YAML defaults). Lowering the capacity cap never evicts running sandboxes; it only blocks new creations and restores until usage drops below the cap.

Standard E2B requires no proprietary extensions or custom console. Before raising `sandbox_backup.keep` above `1`, verify that your E2B provider supports the official independent snapshot API; unsupported providers fail explicitly rather than silently falling back to a single point. When upgrading self-hosted E2B stacks, apply storage-reclamation API and database migrations before upgrading the sandbox gateway and Grasp server. Schedule single-node orchestrator upgrades during maintenance windows with no active workloads, and test reclamation against isolated test sandboxes rather than production sessions. See the [E2B deployment notes](https://github.com/cocofhu/grasp/blob/main/sandbox-gateway/deploy/e2b/README.md) for detailed requirements.
