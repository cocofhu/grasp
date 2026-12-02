---
title: Save, reclaim, and restore sandboxes
navTitle: Sandbox lifecycle
description: Compare idle reclaim, stop, restore, capacity, and cleanup behavior across Docker, Kubernetes, and E2B backends.
section: deploy
order: 40
keywords: [reclaim, restore, E2B, snapshot, Docker, Kubernetes, backup, solo_backup]
---

Settings → General exposes one idle timeout and one global capacity limit. The idle timeout applies to E2B only and defaults to **6 hours (360 minutes)** after the last completed model turn. Docker and Kubernetes sandboxes are never saved or reclaimed for inactivity; their processes continue running until stopped manually, closed, or cancelled. The capacity limit spans every backend and workload and defaults to **15 active sandboxes**, which also serves as the workflow concurrency cap.

![Animation: Docker / Kubernetes save an archive and delete the container on stop, then rebuild and restore; E2B pauses with a snapshot on idle expiry and resumes with memory.](/assets/help/video/lifecycle-en.mp4)

| Behavior | Docker | Kubernetes | E2B |
| --- | --- | --- | --- |
| Idle expiry | Never reclaimed; container and processes keep running | Same | Countdown starts once a model turn completes with an empty queue; regular terminal sessions, background processes, and web views do not reset it. An active local IDE over the Grasp SSH gateway pauses the timer. Native snapshot pause triggers on expiry |
| Stop environment | Save and verify a workspace archive, then delete the container | Save and verify a workspace archive, then delete Deployment, Pods, PVC, and dedicated resources | Native snapshot pause; when keeping multiple recovery points, saves an independent snapshot and releases the guest without duplicate file archives |
| Next use | Recreate environment, restore newest successful archive, reconnect | Same | Restore newest successful snapshot and reconnect |
| Periodic backup while running | None | None | None |
| Cancel run or close session | Delete environment and all recovery points | Same | Delete guest and recovery points; physical disk reclamation is handled by the E2B provider |

File archives preserve the workspace while excluding regenerable directories (`node_modules`, `.venv`, `__pycache__`, `.cache`, and `.pnpm-store`). Docker and Kubernetes restores do not preserve process memory or temporary files outside the workspace; E2B preserves process memory, though open TCP connections and in-flight external requests must reconnect. Host bind mounts are not removed with Docker sandboxes; physical volume deletion on Kubernetes follows the configured StorageClass and CSI reclaim policies.

## Waiting for humans and active work {#active-work}

The idle countdown and **Never auto-reclaim** controls apply to E2B only. The timer starts when a complete model turn finishes with no queued requests (or when a fresh sandbox becomes ready). Generating, thinking, running tools, and awaiting tool results never count as idle, and each completed turn resets the countdown. Timers persist in the database across Grasp restarts. Page polling, WebSockets, IDE/preview views, and ordinary terminal activity do not extend the countdown, so dev servers, downloads, or background commands left behind after a turn are saved and paused with the sandbox on expiry. The sole exception is a local IDE connected through the [SSH gateway](/en/help/local-ide/): while any IDE connection remains active, reclaim is deferred until the last connection closes, at which point a full interval starts again.

To keep a sandbox active indefinitely, right-click the session or run under **Running** in the sidebar and enable **Never auto-reclaim**. The flag is persisted on the session or run and survives restarts, restores, and rebuilds; clearing it grants a fresh idle interval. Exempt sandboxes still consume active capacity slots and remain subject to manual Stop, Cancel, and Close. Docker and Kubernetes sandboxes are never auto-reclaimed, so this menu item is hidden for them.

When a workflow waits for human input after a model turn finishes, its E2B sandbox can be saved and reclaimed on the standard schedule while the workflow remains waiting; Docker and Kubernetes sandboxes remain up while waiting. Submitting a reply restores the sandbox before resuming the node. When multiple nodes share a sandbox, any active node prevents idle reclaim.

Manual Stop follows the same save path and refuses while an active turn or queued request exists. Cancelling a run is a separate terminal action: conversation and workflow history are preserved, while the run's sandbox recovery points are removed.

## E2B idle memory return {#memory-trim}

Files read inside an E2B microVM remain cached in its guest page cache while free memory fragments over time, preventing the host hugepage pool from reclaiming memory and potentially causing new sandbox launches to fail. Ten minutes after a model turn ends, Grasp flushes disk writes, drops guest file cache, and compacts memory so contiguous blocks return to the host. While the sandbox stays idle, Grasp rechecks every 30 minutes and trims only when cached pages exceed `1 GiB`—including sandboxes marked **Never auto-reclaim**. No data is lost and no process is interrupted; only the first subsequent build or large project scan reads from disk again. Docker and Kubernetes containers share the host kernel and do not run memory trimming.

```yaml
sandbox:
  idle_ttl_minutes: 360
  memory_trim_idle_minutes: 10 # negative disables
  memory_trim_interval_minutes: 30
  memory_trim_min_cache_mb: 1024
  max_sandboxes: 15
solo_backup:
  keep: 1
```

## Recovery points and failure handling {#restore-points}

`solo_backup.keep` controls the number of successful recovery points retained for both file archives and E2B snapshots (default `1`, accepts any positive integer; the legacy key name applies to all sandboxes). Older recovery points are pruned only after a new save succeeds. Restore always selects the latest successful recovery point without a manual version picker and never silently falls back if the newest archive is corrupt. Existing archives retain their references under unified tracking rather than being pruned as orphaned history. File archives write to a local directory by default; see [Storage and backups](/en/help/storage/#s3) to store them on S3-compatible object storage.

With `keep: 1`, E2B uses native pause and resume. Larger counts commit independent snapshots via the official E2B snapshot API, release the source guest afterwards, and prune older checkpoints once the new save succeeds. Restore prefers the paused guest and falls back to launching from the latest committed snapshot only when the guest is confirmed absent (the provider guest ID changes while the Grasp sandbox identity remains stable). Retaining multiple points increases storage consumption and save duration without adding periodic backups while running.

If archiving or verification fails, the live workload is left intact. E2B saves follow the provider's standard pause/snapshot durability contract: failed saves never prune prior points, while underlying storage health and physical GC remain the provider's responsibility and unsaved memory is not guaranteed across host power loss.

Failed deletions persist retry intent and retry asynchronously. Because E2B snapshots can share ancestor layers, layers referenced by active snapshots, templates, or live guests are not immediately deleted—so `keep: 1` does not imply a single physical file on disk. Once a VM is confirmed released, it frees its concurrency slot immediately while remaining disk reclamation is tracked in the background.

## Upgrades and operations {#upgrade}

Configure the keys above in YAML or Settings → General (saved UI values override YAML defaults). Lowering the capacity cap never evicts running sandboxes; it only blocks new creations and restores until usage drops below the cap.

Standard E2B requires no proprietary extensions or custom console. Before raising `solo_backup.keep` above `1`, verify that your E2B provider supports the official independent snapshot API; unsupported providers fail explicitly rather than silently falling back to a single point. When upgrading self-hosted E2B stacks, apply storage-reclamation API and database migrations before upgrading the sandbox gateway and Grasp server. Schedule single-node orchestrator upgrades during maintenance windows with no active workloads, and test reclamation against isolated test sandboxes rather than production sessions. See the [E2B deployment notes](https://github.com/cocofhu/grasp/blob/main/sandbox-gateway/deploy/e2b/README.md) for detailed requirements.
