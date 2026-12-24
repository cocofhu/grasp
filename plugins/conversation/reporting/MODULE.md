# Reporting

## Context

Queries and onboarding.

## Responsibilities

Reporting assembles platform status, session usage and token analytics. The Conversation plugin injects a function that counts active sessions from the records and queue stores in one statement. TokenLedger supplies usage and accounting records. Installation stores the price table and the display name for unknown models.

The [HTTP adapter](httpapi/routes.go) serves status, usage events and pricing. Updating prices requires an administrator. The dashboard can include cumulative and local-day totals from one SQL snapshot.

After the caller verifies conversation ownership, [session usage](conversation_task_info.go) aggregates ledger entries across the session’s sandboxes. The response separates estimated cost, unpriced tokens and incomplete accounting.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

Reporting provides dashboard, usage, and pricing views to authenticated handlers.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `installation`
- `tokenledger`
<!-- END GENERATED: allowed dependencies -->

## Invariants

An absent usage report and a reported zero are distinct. The requested timezone determines the boundary of the local day.

## In-process state

The module assembles read views from the data owners.

## Tests

Run `go test ./plugins/conversation/reporting/...` from the repository root.
