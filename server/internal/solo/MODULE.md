# Solo

## Context

Solo and sessions.

## Responsibilities

The record store owns session identity, membership in a folder and workspace, environment key provenance, selected and applied model settings, messages, attachments, and proposals. Pagination keeps a turn together and uses message IDs to order identical timestamps. Recovery marks unfinished replies interrupted without losing files already delivered.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `SessionProposal`
- `SoloCreationKey`
- `SoloMessage`
- `SoloSession`
<!-- END GENERATED: owned tables -->

## Public API

The APIs expose owned session reads, saved messages, delivery and reference projections, and versioned proposal writes. The queue, worker and user confirmation flow belong to Solo flow. The folder service owns workspace preparation.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `artifact`
- `tokenledger`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Only the account owner may read a session. Each session has its own revocable chat binding. Lifecycle writes compare the binding version. While stopping, tool grants are revoked and the saved binding remains available for cleanup retries. Deleting a session leaves only the digest of its creation key so a replay cannot reclaim the former artifact namespace. The saved request and accepted draft are separate from the transcript. Proposal writes compare the expected version so cancellation and confirmation cannot both win.

## In-process state

The record store has no independent goroutines.

## Tests

Run `go test ./internal/solo/...` from `server/`.
