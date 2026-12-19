---
title: Troubleshoot common problems
navTitle: Troubleshooting
description: Diagnose credential, clone, capacity, preview, and configuration issues at the stage that failed.
section: support
order: 10
keywords: [401, 403, 404, clone failed, timeout, capacity, OOM, failed, model unavailable, reclaim]
---

## Identify the failing stage {#diagnose}

Open the sandbox info panel in the chat and record the first failing stage, exact error text, active agent and model group, sandbox gateway backend, and whether the sandbox was freshly created or restored. Preserve surrounding log context while redacting secrets and credentials, then follow the matching row below:

| Symptom | Check first | Next step |
| --- | --- | --- |
| Unavailable model group, empty model list, or API 401 | Credential validity, API endpoint and protocol, agent bindings | Refresh the account in Credentials or pick another active group, then verify with a short turn. [Model groups and agents](/en/help/agents-models/) |
| Clone 401, 403, or missing branch | Clone URL, host, protocol, and repository permissions | Verify the stored credential and retry against an accessible branch. [Repositories and Git access](/en/help/repositories/) |
| Sandbox stuck preparing | First-time image pull, template config, bootstrap logs, and gateway `/healthz` | Inspect the first error in gateway logs, then verify readiness timeout and template resources. [Gateway and previews](/en/help/gateway/) |
| Sandbox capacity limit | Current usage, limit and sandboxes still terminating | Confirm all chats in the project are idle before stopping its sandbox, or raise the limit. [General settings](/en/help/settings/#sandbox-capacity) |
| Preview unavailable | Listening process, `set_preview` registration, exposure policy | Verify the server from a sandbox terminal, then check gateway exposure rules. [Gateway and previews](/en/help/gateway/#preview) |
| Saved setting seems ineffective | Active value source, env lock state, runtime vs. startup scope | Verify configuration precedence and test with a fresh sandbox when required. [Deployment configuration](/en/help/configuration/#precedence) |
| Attachments missing after restoring a backup | Database and attachment directory backup timestamps | Restore both from the same backup set and verify any custom `storage.blobs_root` path. [Storage and backups](/en/help/storage/#backup) |

## A turn stalls or ends early {#timeouts}

If the agent asked a question, answer in chat. Otherwise check sandbox readiness, the current turn and the queue. Builds and long commands can run quietly, so check CPU and disk activity.

A handoff runs in a separate conversation. Choose **Open conversation** in the notification to check the recipient's queue and output. If the notification has disappeared, select the recipient’s chat from **More actions** (…) in the source chat. If no chat opened, check the [`agent_handoff` grant](/en/help/grasp-tool/#handoff). Creating a workspace also needs `workspace_create`. For `ready: false`, [fix or exclude failed repositories](/en/guide/workspaces/#retry) and retry the handoff with the same arguments.

## Check idle reclaim and restore {#restore}

E2B sandboxes automatically reclaim when idle and restore from snapshots on next use. Inspect whether the sandbox info panel reports stopped, saving, or restoring; to keep a dev server alive, check the **Keep running** toggle or active local IDE SSH connections. Docker and Kubernetes sandboxes are never auto-reclaimed; see [Sandbox lifecycle](/en/help/sandbox-lifecycle/) for the full comparison.

When reporting an issue, include the Grasp and sandbox gateway versions, backend driver, reproduction steps, and the earliest error message: [Open an issue](https://github.com/cocofhu/grasp/issues/new).
