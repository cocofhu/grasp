# Solo

## Context

Solo and sessions.

## Responsibilities

Context: Solo and sessions. Solo owns the session record and saved transcript,
including environment key provenance, selected and applied settings, turn
history, and attachments. The Solo tables retain migration positions 42 and 43.

The Solo record store applies the existing authorization and pagination queries.
Its API values describe sessions, saved messages, reference facts, and turn
results. HTTP projects those values into the existing workspace and drawer
responses. The stored language is preserved and defaults as before for an old
record. Pagination keeps a turn together and breaks a same-time tie by ID.

SavedTurnStates reads message identities and status for a bounded set of user message IDs in one session. This lookup is independent of the transcript page and does not load message bodies.

On restart, a reply created by early file delivery may still lack a final status. Recovery stops that reply in place together with its user row, preserving the original files and leaving completed replies untouched.

Solo flow owns the FIFO, its single worker and publication. It provides
artifact delivery facts to the transcript write and calls the existing workspace
changes cleanup on the same transaction between message and session deletion.
The model handoff sequencing and cross-table write belong to the existing
orchestration until the transaction migration in #1474.

The record store has no independent goroutines. The existing test suites replay
Solo lifecycle, context switches, replies, references, history pagination and
the authorized workspace and embedded HTTP surface.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `SoloMessage`
- `SoloSession`
<!-- END GENERATED: owned tables -->

## Public API

On an authorized workflow writer's session detail read, the HTTP handler projects the stable IDs of replies still waiting for dispatch as `workflowPendingIds`. An empty array confirms no such replies remain. An absent field provides no evidence of dispatch. The Solo queue's `busy` and `waiting` values describe the queue alone.

Consumers read and write sessions and messages through the Solo API and record store.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `artifact`
- `sandbox`
- `tokenledger`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Stored language and transcript pagination preserve their existing defaults and ordering.

The [model handoff write](api/model_handoff.go) marks the session bound to the
specific Sandbox. Solo flow calls it before disconnecting the old client and
again in the unit of work that commits the new route.

The [file delivery reply writer](api/file_delivery.go) appends the attachment
to the existing assistant reply for a turn. It creates the original reply
placeholder if the turn has no saved reply. The reply and receipt commit
together.

## In-process state

The record store has no independent goroutines.

## Tests

Run `go test ./internal/solo/...` from `server/`.
