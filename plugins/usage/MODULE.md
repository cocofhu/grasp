# Token ledger

## Context

Shared platform services.

## Responsibilities

Persist usage reports for actual Agent operations, save events and receipts, and provide queries for Reporting, Conversation, and Installation.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `TokenUsageEvent`
- `TokenUsageReport`
<!-- END GENERATED: owned tables -->

The SQL tables are `token_usage_events` and `token_usage_reports`. Their definitions are in `internal/store`. The composition root registers them using [`schema.Tables`](schema/schema.go).

## Public API

[Usage](plugin.go) supplies the same [Reporter](api/usageinput/report.go) to Sandbox and Agent Loop. Sandbox reports each live operation before combining login attempts. On recovery Agent Loop submits the report returned by the observer with the original operation ID, time, outcome and per-model measurements. The [module](module.go) owns the journal and [projects reports into events](internal/app/ledger.go).

[Reader and SessionReader](api/ledger.go) expose [usage and event data](api/usage.go). Callers use [ReaderFor and SessionReaderFor](api/queries/reader.go) to bind a database or the caller's transaction.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
None.
<!-- END GENERATED: allowed dependencies -->

Reporting and Conversation own pricing, time windows, page output, and API responses. The ledger exposes events, aggregate usage, and receipt status.

## Invariants

The recorder first tries to journal a report to S3. It then tries to commit the receipt and event in one SQL transaction even if journaling failed. A failed SQL commit leaves a successful journal entry available for replay. If both writes fail, only the running recorder retains the report for retry. Replay deduplicates by source, conversation ID and operation ID, and completed reports remain stable. Unmeasured and reported-zero values retain distinct meanings. Conversation queries use the caller's existing read-only transaction.

## In-process state

Each database binds one recorder. Its retry loop processes uncommitted reports and the in-memory copies retained after a storage failure. The plugin registers a stop hook to join the retry loop before Storage closes the database.

## Tests

Run `go test ./plugins/usage/...` from the repository root. The in-memory fake and SQLite run the same contracts. Tests also cover replay across server restarts and recovery from database failures.
