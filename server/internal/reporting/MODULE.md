# Reporting

## Context

Queries and onboarding.

## Responsibilities

Reporting assembles the platform dashboard and the token analytics, event and
price responses. Run and Solo own the activity counts. Workspace owns the
profile and the price setting. Workflow supplies the current workflow count and
defaults, and Tokenledger supplies usage and accounting.

[`httpapi`](httpapi/routes.go) serves the platform status and token analytics,
event and pricing routes. The HTTP layer supplies the admin check for pricing
writes and the count of busy waiting runs from the active workflow visits.

The dashboard reads running workflows, queued workflows and active Solo
sessions in that order before it reads usage. Its constructor specifies
whether the caller needs token totals. The authenticated Solo task endpoint
keeps its ownership check before Reporting starts the existing read-only
transaction for usage and linked workflow runs.

The existing ledger and pricing HTTP characterization exercises the normal
routes, including null and zero usage, current prices, timezone handling and
access checks.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

Reporting provides dashboard, usage, and pricing views to authenticated handlers.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `run`
- `solo`
- `tokenledger`
- `workflow`
- `workspace`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Activity and usage reads preserve their original ordering and read-only transaction scope.

## In-process state

The module assembles read views from the data owners.

## Tests

Run `go test ./internal/reporting/...` from `server/`.
