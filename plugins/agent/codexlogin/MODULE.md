# Codex login renewal

## Context

Agents and models.

## Responsibilities

Renew Codex logins and notify running instances when a credential changes.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

[Agent](../plugin.go) creates one login source with [New](module.go) and passes it to the [sandbox hub](../../sandbox/runtime/codex_login_hub.go). During server assembly, `Connect` receives the hub through [LoginNotifier](internal/app/manager.go) and installs the credential hooks. The runtime owns instance selection, copy versions and delivery retries.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `credential`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Credential saves each renewal with a compare-and-swap before notification. A temporary storage failure keeps the rotated login in memory for retry. Only the credential ID and a copy without the refresh token reach the notifier. A failed refresh sends no update. A failed delivery leaves the new login available for retry. Revocation invalidates the cached copy. A later user sign-in takes precedence.

## In-process state

The [server](../../../cmd/grasp/services.go) starts polling after project sandboxes and session references have been reconciled. Installation alone starts no polling. The manager owns periodic renewal, in-flight requests and pending saves. Agent shutdown stops the loop, drains any rotation in progress and retries pending saves before storage closes.

A [per-credential lock](internal/app/delivery.go) orders notification and invalidation. A renewal or background sign-in checks its generation after storage returns, so a completed revocation prevents a late broadcast. The manager releases the entry when the last operation finishes. Store and token requests run outside the delivery lock, and instance writes never hold the manager lock.

## Tests

Run `go test ./plugins/agent/codexlogin/... ./cmd/grasp -run Codex` from the repository root. The [notifier tests](internal/app/notifier_test.go) record credential IDs and fingerprints. The [integration tests](../../../cmd/grasp/codex_login_test.go) cover delivery, authentication retries and cancellation by conversation. The [compiled product test](../../../cmd/grasp/codex_lifecycle_test.go) advances a virtual clock through device login, reconciliation, renewal and shutdown.
