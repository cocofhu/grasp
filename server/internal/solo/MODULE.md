# Solo

## Context

Solo and sessions.

## Responsibilities

The record store owns session identity, membership in a project and workspace, environment key provenance, selected and applied model settings, messages, attachments, and creation keys. Pagination keeps a turn together and uses message IDs to order identical timestamps. Recovery marks unfinished replies interrupted without losing files already delivered.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `SoloCreationKey`
- `SoloMessage`
- `SoloSession`
<!-- END GENERATED: owned tables -->

## Public API

The APIs expose owned session reads, saved messages, delivery and reference projections, and idempotent session creation. Solo flow owns the queue, worker, and handoff operation. The project service owns workspace preparation. `LockHandoffSource` checks the active source and its token under a row lock until the new conversation and its first receipt commit.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `artifact`
- `tokenledger`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Only the account owner may read a session. Each session has its own revocable chat binding. Lifecycle writes compare the binding version. While stopping, tool grants are revoked and the saved binding remains available for cleanup retries. Deleting a session leaves only the digest of its creation key so a replay cannot reclaim the former artifact namespace. Deleting a workspace retains its conversation history as read-only unless the user explicitly chooses to delete those conversations too.

## In-process state

The record store has no independent goroutines.

## Tests

Run `go test ./internal/solo/...` from `server/`.
