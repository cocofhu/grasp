# Token ledger

## Context

Shared platform services.

## Responsibilities

Persist usage reports for actual Agent operations, save events and receipts, and provide queries for Reporting, Solo, and Workspace.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `TokenUsageEvent`
- `TokenUsageReport`
<!-- END GENERATED: owned tables -->

The SQL tables are `token_usage_events` and `token_usage_reports`. Their definitions are in `internal/store`. The composition root registers them in the original order using [`schema.Tables`](schema/schema.go).

## Public API

[Writer, Reader, and ThreadReader](api/ledger.go), plus [usage input](api/usage.go). The composition root wires the write side with [`Module`](module.go) and manages its journal. Existing read entry points use [`ReaderFor` and `ThreadReaderFor`](reader.go) to bind a database or the caller's transaction.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
None.
<!-- END GENERATED: allowed dependencies -->

The composition root supplies the [run attribution query](api/attribution.go) for writes. Reporting and Solo own pricing, time windows, page output, and API responses. The ledger exposes events, aggregate usage, and receipt status.

## Invariants

Persist the journal before committing the receipt and event in one transaction. Replay deduplicates by operation ID, and completed reports remain stable. Unmeasured and reported-zero values retain distinct meanings. Run and workflow names are write-time snapshots. Solo queries use the caller's existing read-only transaction.

## In-process state

Each database binds one recorder. Its retry loop processes uncommitted reports and the in-memory copies retained after a storage failure. The composition root stops the recorder on application shutdown.

## Tests

Run `go test ./internal/tokenledger/...` from `server/`. The in-memory fake and SQLite run the same contracts. Tests also cover old journal replay and recovery from database failures.
