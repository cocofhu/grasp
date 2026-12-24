# Codex login renewal

## Context

Agents and models.

## Responsibilities

Renew Codex logins and notify the attached sandbox that its credential changed.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

[New](module.go) binds Credential renewal records to Runtime's attached sandbox interface. The module exposes `Start` and `Stop` for the background renewal loop.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `credential`
- `runtime`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Credential persists a renewal with the existing compare-and-swap operation. The successful save precedes notification. Failed saves keep the rotated login in memory for retry while sharing only the sandbox-safe copy. A later user sign-in takes precedence.

## In-process state

The manager owns periodic renewal, in-flight requests and pending saves. Stop drains a rotation already in progress and retries any pending save.

## Tests

Run `go test ./plugins/agent-loop/codexlogin/...` from the repository root. The [chat renewal tests](internal/app/resident_turn_test.go) cover authentication retries and cancellation by conversation.
