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

[New](module.go) accepts credential storage and a [LoginNotifier](internal/app/manager.go). [Agent Loop](../plugin.go) supplies the notifier and registers the manager as the login source before starting the renewal loop. The runtime owns instance selection, copy versions and delivery retries.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `credential`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Credential saves each renewal with a compare-and-swap before notification. A temporary storage failure keeps the rotated login in memory for retry. Only the credential ID and a copy without the refresh token reach the notifier. A failed refresh sends no update. A failed delivery leaves the new login available for retry. Revocation invalidates the cached copy. A later user sign-in takes precedence.

## In-process state

The manager owns periodic renewal, in-flight requests and pending saves. Stop drains a rotation already in progress and retries any pending save.

A [per-credential lock](internal/app/delivery.go) orders notification and invalidation. A renewal or background sign-in checks its generation after storage returns, so a completed revocation prevents a late broadcast. The manager releases the entry when the last operation finishes. Store and token requests run outside the delivery lock, and instance writes never hold the manager lock.

## Tests

Run `go test ./plugins/agent-loop/codexlogin/... ./plugins/agent-loop -run TestCodex` from the repository root. The [notifier tests](internal/app/notifier_test.go) record credential IDs and fingerprints. The [plugin tests](../codex_login_test.go) cover wiring, delivery, authentication retries and cancellation by conversation.
