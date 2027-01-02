# Token ledger

## Context

Shared platform services.

## Responsibilities

[Project usage](api/queries/reader.go) consumes a subquery of retained shared chat IDs from the authorized project and its execution owner. It reads the same events and reports as session totals, including incomplete measurements. Removing a chat from the visible scope leaves its accounting receipts intact.

Persist usage reports for Agent operations and maintain their events and receipts. Calculate installation analytics, event details and estimated costs from the same ledger.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `TokenUsageEvent`
- `TokenUsageReport`
<!-- END GENERATED: owned tables -->

The SQL tables are `token_usage_events` and `token_usage_reports`. Their definitions are in `internal/store`. The composition root registers them using [`schema.Tables`](schema/schema.go).

## Public API

[Usage](plugin.go) supplies the same [Reporter](api/usageinput/report.go) to Sandbox and Agent Loop. Sandbox reports each live operation before combining login attempts. On recovery Agent Loop submits the report returned by the observer with the original operation ID, time, outcome and per-model measurements. The [module](module.go) owns the journal and [projects reports into events](internal/app/ledger.go).

[Reader and SessionReader](api/ledger.go) expose [usage and event data](api/usage.go). Callers use [ReaderFor](api/queries/reader.go) to bind a database or the caller's transaction.

[Usage routes](routes/routes.go) serve the [four token operations](openapi/paths/tokenledger.yaml) to authenticated users. Only administrators can replace the price table. [Session usage](api/stats/conversation_task_info.go) aggregates across sandboxes after [Agent Loop checks ownership](../agent-loop/execution/session/task_info.go).

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
None.
<!-- END GENERATED: allowed dependencies -->

Route inputs bind the ledger to the [price settings](../identity/installation/api/pricing/settings.go) supplied by Identity. Installation owns the stored setting and unknown-model alias. Usage validates prices and [computes costs](api/pricing/table.go) for input, output, cache reads and cache writes per million tokens.

## Invariants

The recorder first tries to journal a report to S3. It then tries to commit the receipt and event in one SQL transaction even if journaling failed. A failed SQL commit leaves a successful journal entry available for replay. If both writes fail, only the running recorder retains the report for retry. Replay deduplicates by source, conversation ID and operation ID, and completed reports remain stable. Unmeasured and reported-zero values retain distinct meanings. All pages of an event scan share one read snapshot. [Summary and detail](api/stats/token_ledger_rows.go) resolve the same model key and use the current table to price past usage. Unpriced tokens remain in totals.

## In-process state

Each database binds one recorder. Its retry loop processes uncommitted reports and the in-memory copies retained after a storage failure. The plugin registers a stop hook to join the retry loop before Storage closes the database.

## Tests

Run `./scripts/with-test-postgres.sh go test ./plugins/usage/...` from the repository root. The in-memory fake and PostgreSQL run the same contracts. Tests cover replay across server restarts and recovery from database failures. Run `./scripts/with-test-postgres.sh go test ./plugins/http/handlers -run TestUsageStatsAcrossLocalMidnight` for the authenticated HTTP flow.
