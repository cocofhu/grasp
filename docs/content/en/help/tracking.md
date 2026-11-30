---
title: Board, notifications, usage, and audit
navTitle: Tracking and audit
description: Follow active work on the run board, check notifications and artifacts, analyze tokens and cost by model, and query or export the audit log.
section: use
order: 55
keywords: [board, notifications, artifacts, usage, tokens, cost, pricing, audit, export]
---

## Run board {#board}

The board summarizes current execution: running work, tasks waiting for people, and recently finished runs, with usage for the last 24 hours, 7, 30, or 90 days, or all history. Items waiting for people open the matching gate or clarification; open All runs to filter run by run.

## Notifications {#notifications}

Finished runs (completed, failed, or cancelled) appear in Notifications, with read state kept per account and filters for all, unread, and read. Runs that finished before an account first used notifications count as history and start out read.

## Artifacts {#artifacts}

The Artifacts page collects files produced by workflow runs and agent sessions by source. Filter by workflow or session, sort by time, and preview images, PDF, Markdown, HTML, and text source; the original file can always be downloaded in full. Artifacts are versioned: overwriting a name creates a new version, and versions already sent to someone stay unchanged.

## Usage and cost {#usage}

Usage analytics shows reported tokens by source (workflows, Solo), model, and run: overview, breakdown and ranking, time and execution patterns, and model and run details. Unreported usage is not shown as 0, and the page warns when some turns lack data.

Admins can set model prices per million tokens for input, output, cache reads, and cache writes. Cost is estimated at query time from the current prices; models without a price are not costed. Model names match exactly first, then case-insensitively.

## Audit log {#audit}

Settings → Audit records who did what and when, with filters and export. Recorded actions include:

| Area | Actions |
| --- | --- |
| Workspace and workflows | Workspace configuration changes; workflow create, update, delete, and publish |
| Runs | Start, cancel, completion, failure, and cancellation; node takeover |
| Gates | Decisions; share link creation, regeneration, revocation, and use |
| Tools and export | Agent MCP tool calls; audit export |

Callers are either signed-in users or a user API key from the [workflow API](/en/help/api/). Secret values in run environment variables are masked in audit records.
