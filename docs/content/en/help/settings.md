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

Changes apply to subsequent idle checks. Check the backend and auto-pause status in the chat’s sandbox info panel. Project owners can enable **Keep sandbox running** under **Project → Settings** to prevent idle suspension even after all chats close. The YAML key is `sandbox.idle_ttl_minutes`.

## Sandbox limit {#sandbox-capacity}

**Default 15, minimum 1.** All backends share this limit. Provisioning, active and terminating sandboxes all count. The limit restricts new sandboxes and restores. Chats in one project share a single slot.

**Sandboxes in use** at the top of Sandbox resources shows current usage against the limit and refreshes every 5 seconds. Lowering the cap allows existing workloads to finish and holds new requests until slots become available. YAML key: `sandbox.max_sandboxes`.

## Memory per sandbox {#sandbox-memory}

**Default 0 (follows gateway or template defaults).** Any nonzero value must be at least `1024` MiB and applies to newly created sandboxes only. Docker and Kubernetes values must fit within the gateway resource cap, while E2B values must match the selected template specification. The agent, build processes, and embedded browser share this memory allocation.

Create a new sandbox to verify the applied limit, or enter `0` to clear the override. YAML key: `sandbox.sandbox_memory_mb`; setting the `GRASP_SANDBOX_MEMORY_MB` environment variable locks this UI field.

## Agent inactivity timeout {#agent-idle}

**Default 20 minutes; UI range 2–120 minutes.** If no output, CPU activity, or disk activity occurs for this interval, Grasp attempts one recovery before ending the turn if inactivity persists. Changes apply starting on the next turn.

Turn inactivity and sandbox readiness have separate timeouts. Configure inactivity with `sandbox.chat_idle_timeout_seconds` or `GRASP_CHAT_IDLE_SEC`.

## Workspace and branding {#workspace-brand}

| Field | Effect |
| --- | --- |
| Workspace name and description | Updates the workspace's displayed name and summary. |
| Unknown model display name | Updates the fallback label in usage reports, chart legends, and chat details (up to 64 characters; blank restores the default). Historical usage retains its original attribution. |
| Product name | Admins can customize the product name shown in the sidebar and app home (up to 40 characters; blank defaults to Grasp). |
| Home subtitle | Admins can customize the subtitle on the application home page (up to 80 characters; blank uses the active language's default). |

See the [Configuration index](/en/help/configuration-reference/) for deployment keys and [Deployment configuration](/en/help/configuration/) for gateway and backend behavior.
