# Token ledger

## Context

Shared platform services.

## Responsibilities

Persist usage reports for actual Agent operations, save events and receipts, and provide queries for Reporting, Conversation, and Workspace.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `TokenUsageEvent`
- `TokenUsageReport`
<!-- END GENERATED: owned tables -->

The SQL tables are `token_usage_events` and `token_usage_reports`. Their definitions are in `internal/store`. The composition root registers them using [`schema.Tables`](schema/schema.go).

## Public API

[Writer, Reader, and SessionReader](api/ledger.go), plus [usage input](api/usage.go). The writer converts each API entry into a [usage report](internal/app/ledger.go) for recording and per-model attribution. The composition root wires the write side with [`Module`](module.go) and manages its journal. Callers use [`ReaderFor` and `SessionReaderFor`](api/queries/reader.go) to bind a database or the caller's transaction.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
None.
<!-- END GENERATED: allowed dependencies -->

Reporting and Conversation own pricing, time windows, page output, and API responses. The ledger exposes events, aggregate usage, and receipt status.

## Invariants

Persist the journal before committing the receipt and event in one transaction. Replay deduplicates by source, conversation ID and operation ID, and completed reports remain stable. Unmeasured and reported-zero values retain distinct meanings. Conversation queries use the caller's existing read-only transaction.

## In-process state

Each database binds one recorder. Its retry loop processes uncommitted reports and the in-memory copies retained after a storage failure. The composition root stops the recorder on application shutdown.

## Tests

Run `go test ./plugins/identity/usage/...` from the repository root. The in-memory fake and SQLite run the same contracts. Tests also cover replay across server restarts and recovery from database failures.
