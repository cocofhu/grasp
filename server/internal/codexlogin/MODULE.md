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

`CodexLoginManager` uses Credential renewal records and Runtime's attached sandbox interface.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `credential`
- `runtime`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Credential persists renewal with the existing compare-and-swap operation. Sandbox notification follows a successful save.

## In-process state

The manager owns periodic renewal and sandbox notification coordination.

## Tests

Run `go test ./internal/services -run 'TestCodexLogin'` from `server/`.
