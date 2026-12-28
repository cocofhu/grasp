# Platform status

## Context

Queries and onboarding.

## Responsibilities

The [platform status reader](status.go) counts active sessions from the records and queue stores in one statement. It reads cumulative and local-day totals in a single ledger query and checks receipt completeness through the same cutoff. [Conversation routes](../routes/routes.go) receive this reader directly, so an absent or failing token report does not affect the authenticated status endpoint.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

[Reader](api/status.go) exposes only the platform status query. The [Usage plugin](../../usage/MODULE.md) serves analytics, events and pricing separately.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `tokenledger`
<!-- END GENERATED: allowed dependencies -->

## Invariants

An absent usage report and a reported zero are distinct. The requested timezone determines the boundary of the local day.

## In-process state

The module assembles read views from the data owners.

## Tests

Run `go test ./plugins/conversation/platformstatus/...` and `go test ./plugins/http/handlers -run TestPlatformStatusIndependentOfReporting` from the repository root.
