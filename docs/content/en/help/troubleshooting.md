---
title: Troubleshoot common problems
navTitle: Troubleshooting
description: Diagnose credential, clone, capacity, preview, and configuration issues at the stage that failed.
section: support
order: 10
keywords: [401, 403, 404, clone failed, timeout, capacity, OOM, failed, model unavailable, reclaim]
---

## Identify the failing stage {#diagnose}

Open the run detail, inbox, or Solo sandbox info panel and record the first failing stage, exact error text, active agent and model group, sandbox gateway backend, and whether the sandbox was freshly created or restored. Preserve surrounding log context while redacting secrets and credentials, then follow the matching row below:

| Symptom | Check first | Next step |
| --- | --- | --- |
| Unavailable model group, empty model list, or API 401 | Credential validity, API endpoint and protocol, agent bindings | Refresh the account in Credentials or pick another active group, then verify with a short turn. [Model groups and agents](/en/help/agents-models/) |
| Clone 401, 403, or missing branch | Clone URL, host, protocol, and repository permissions | Verify the stored credential and retry against an accessible branch. [Repositories and Git access](/en/help/repositories/) |
| Sandbox stuck preparing | First-time image pull, template config, bootstrap logs, and gateway `/healthz` | Inspect the first error in gateway logs, then verify readiness timeout and template resources. [Gateway and previews](/en/help/gateway/) |
| Capacity error or queued run | Live slot usage vs. limit, sandboxes still tearing down | Stop unused sessions or raise the limit; Docker and Kubernetes hold slots until explicitly released. [General settings](/en/help/settings/#sandbox-capacity) |
| Preview unavailable | Listening process, `set_preview` registration, exposure policy | Verify the server from a sandbox terminal, then check gateway exposure rules. [Gateway and previews](/en/help/gateway/#preview) |
| Saved setting seems ineffective | Active value source, env lock state, runtime vs. startup scope | Verify configuration precedence and test with a fresh sandbox when required. [Deployment configuration](/en/help/configuration/#precedence) |
| Attachments missing after restoring a backup | Database and attachment directory backup timestamps | Restore both from the same backup set and verify any custom `storage.blobs_root` path. [Storage and backups](/en/help/storage/#backup) |

## A turn stalls or ends early {#timeouts}

Check run details to distinguish sandbox provisioning waits, agent inactivity timeouts, node hard duration caps, and human gates. Active builds and shell commands generate CPU and disk I/O that count toward agent activity. If a turn has ended, save the relevant logs and artifacts before re-running a minimal step in a healthy sandbox. See [Deployment configuration](/en/help/configuration/#time-limits) for all four limits.

## An Agent cannot find or take a credential {#agent-credentials}

| Symptom | Cause and fix |
| --- | --- |
| A credential is missing from `list_credentials` | It is disabled or revoked, has no secret, or is someone else's **Only me** credential; workflow nodes only see shared credentials |
| A workflow node has no credential tools | The node's Agent lacks the **Use credentials** capability; see [Agent Studio](/en/help/agent-studio/#capabilities). Changes apply from the node's next start |
| `use_credential` reports the sandbox is not ready or the write failed | Retry once the sandbox is ready; if it still fails, look for `agent credential placement failed` in the server log |
| The target path is inside the workspace | Config files cannot be written into the workspace (it is archived with the session); move the path outside the workspace on the credential |
| The Agent still uses an old value | Changing a credential takes the old files back; ask the Agent to call `use_credential` again |

See [Agent credentials](/en/help/agent-credentials/).

## Check idle reclaim and restore {#restore}

E2B sandboxes automatically reclaim when idle and restore from snapshots on next use. Inspect whether the sandbox info panel reports stopped, saving, or restoring; to keep a dev server alive, check the **Keep running** toggle or active local IDE SSH connections. Docker and Kubernetes sandboxes are never auto-reclaimed; see [Sandbox lifecycle](/en/help/sandbox-lifecycle/) for the full comparison.

When reporting an issue, include the Grasp and sandbox gateway versions, backend driver, reproduction steps, and the earliest error message: [Open an issue](https://github.com/cocofhu/grasp/issues/new).
