---
title: General settings explained
navTitle: General settings
description: Look up the defaults, scope, effective timing, and verification method for each field in General settings.
section: use
order: 50
keywords: [General, settings, capacity, idle reclaim, memory, timeout, GRASP_CHAT_IDLE_SEC, GRASP_SANDBOX_MEMORY_MB]
---

Open Settings → General. The page lists Workspace information, Brand copy, and Sandbox resources in a single column; after editing, use **Save** at the bottom, which stays visible while you scroll. Expand **About these limits** at the bottom of Sandbox resources to see the source and rules for each numeric field. Fields overridden by environment variables are marked **Env locked** and appear read-only; administrators must update the deployment configuration and restart the relevant service to change them.

## E2B idle reclaim time {#sandbox-idle}

**Default 360 minutes; minimum 1 minute.** Applies to automatic idle reclaim on E2B backends only. The countdown begins once a complete model turn finishes and the message queue is empty; viewing the web UI, opening previews, or using a regular terminal does not reset it. While a local IDE remains connected through the Grasp SSH gateway, reclaim is deferred until the last connection closes, after which a fresh interval starts.

Changes take effect on subsequent idle checks and can be verified alongside the backend type in Solo's sandbox info panel. To exempt a single session, toggle **Never auto-reclaim** from the sidebar context menu or **Keep running** in the sandbox info panel. Docker and Kubernetes sandboxes are released when stopped, closed, or cancelled. YAML key: `sandbox.idle_ttl_minutes`.

## Sandbox limit {#sandbox-capacity}

**Default 15; minimum 1.** Shared across all workloads and backends; sandboxes that are provisioning, active, or still tearing down all count toward the cap. Once reached, new creations and restores are throttled and incoming workflow runs queue; this cap also serves as the workflow concurrency limit.

**Sandboxes in use** at the top of Sandbox resources shows current usage against the limit and refreshes every 5 seconds. Lowering the cap allows existing workloads to finish and holds new requests until slots become available. YAML key: `sandbox.max_sandboxes`.

## Memory per sandbox {#sandbox-memory}

**Default 0 (follows gateway or template defaults).** Any nonzero value must be at least `1024` MiB and applies to newly created sandboxes only. Docker and Kubernetes values must fit within the gateway resource cap, while E2B values must match the selected template specification. The agent, build processes, and embedded browser share this memory allocation.

Create a new sandbox to verify the applied limit, or enter `0` to clear the override. YAML key: `sandbox.sandbox_memory_mb`; setting the `GRASP_SANDBOX_MEMORY_MB` environment variable locks this UI field.

## Agent inactivity timeout {#agent-idle}

**Default 20 minutes; UI range 2–120 minutes.** If no output, CPU activity, or disk activity occurs for this interval, Grasp attempts one recovery before ending the turn if inactivity persists. Changes apply starting on the next turn.

Turns terminated for inactivity are marked in run details. Canvas node duration limits and sandbox readiness timeouts are configured independently. YAML key `sandbox.chat_idle_timeout_seconds` and environment variable `GRASP_CHAT_IDLE_SEC` are specified in seconds.

## Workspace and branding {#workspace-brand}

| Field | Effect |
| --- | --- |
| Workspace name and description | Updates the workspace's displayed name and summary. |
| Unknown model display name | Updates the fallback label in usage reports, chart legends, and run details (up to 64 characters; blank restores the default). Historical usage retains its original attribution. |
| Product name | Admins can customize the product name shown in the sidebar and app home (up to 40 characters; blank defaults to Grasp). |
| Home subtitle | Admins can customize the subtitle on the application home page (up to 80 characters; blank uses the active language's default). |

See the [Configuration index](/en/help/configuration-reference/) for deployment keys and [Deployment configuration](/en/help/configuration/) for gateway and backend behavior.
