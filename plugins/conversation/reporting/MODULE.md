# Reporting

## Context

Queries and onboarding.

## Responsibilities

The [platform status reader](../platformstatus/status.go) counts active sessions from the records and queue stores in one statement. It reads cumulative and local-day totals in a single ledger query and checks receipt completeness through the same cutoff. [Conversation routes](../routes/routes.go) receive this reader directly, so an absent or failing token report does not affect the authenticated status endpoint.

The [reporting HTTP adapter](httpapi/routes.go) serves token analytics, usage events and pricing. TokenLedger supplies usage and accounting records. Installation stores the price table and the display name for unknown models. Updating prices requires an administrator.

After the caller verifies conversation ownership, [session usage](conversation_task_info.go) aggregates ledger entries across the session’s sandboxes. The response separates estimated cost, unpriced tokens and incomplete accounting.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

[Reader](../platformstatus/api/status.go) exposes only the platform status query. The token report service provides usage and pricing views separately.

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

Run `go test ./plugins/conversation/platformstatus/... ./plugins/conversation/reporting/...` and `go test ./plugins/http/handlers -run TestPlatformStatusIndependentOfReporting` from the repository root.
