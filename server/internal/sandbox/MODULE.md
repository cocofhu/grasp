# Sandbox

## Context

Sandbox and execution.

## Responsibilities

Sandbox owns the records for guest identity, admission, recovery and archived
output. The sandbox and sandbox log tables stay at migration positions 13 and
14. The record store preserves run-node selection, the original status
predicates, and attribution of output captured before provider teardown.

Desktop and proxy handlers consume the persisted connection projection. The
run log export uses captures ordered by node and capture time. The list and
detail responses add the existing live gateway observation after reading the
stored record.

The [resident service](../sandboxops/MODULE.md) coordinates the process-local
capacity mutex, per-resident locks and live connection map. Admission takes
the settings row lock and reserves a slot in the same transaction. Recovery
saves the point before releasing compute, and cleanup retains its intent
until external operations finish. The cross-table work is tracked in #1474.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `Sandbox`
- `SandboxLog`
<!-- END GENERATED: owned tables -->

## Public API

Consumers use the sandbox record store and the existing admission, connection, and recovery operations.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `agentcatalog`
- `modelconfig`
- `project`
- `tokenledger`
- `workflow`
- `workspacechanges`
<!-- END GENERATED: allowed dependencies -->

## Invariants

The record store uses `database.Handle` for the supplied GORM session. Reads from a transaction retain that connection, and callers that supply a statement context retain its cancellation.

Admission reserves capacity with the original settings row lock. Recovery saves the point before releasing compute.

The Lifecycle Run removal unit of work uses the [Run deletion contract](api/run_deletion.go) to delete persistent logs and sandbox rows in that order. The operation uses database records only.

The Solo flow route handoff uses the [Solo route write](api/solo_route.go) to
save the resident binding and endpoint before marking the session in the same
transaction.

The [Artifact file namespace fallback](api/artifact_file.go) locks the
highest-ID Sandbox for the recorded Run ID when the file-save unit finds no
Run row.

## In-process state

The resident service in Sandbox operations owns the capacity lock, resident
locks and live connection registry.

## Tests

Run `go test ./internal/sandbox/...` from `server/`.
