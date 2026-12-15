# Chat sessions

## Context

Solo and sessions.

## Responsibilities

Coordinate pending chat turns, steering, cancellation, and reconnectable event streams.

For queues configured with snapshot persistence, save each edit and the start marker before publishing or dispatching it. A failed edit leaves the previous queue visible. If COMMIT fails after the statements succeed, verify the ordered snapshot before acknowledging it.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `ChatPendingTurn`
- `WorkflowTurn`
<!-- END GENERATED: owned tables -->

## Public API

The session, pending queue, and stream types expose the current turn state to workflow and Solo callers.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
None.
<!-- END GENERATED: allowed dependencies -->

## Invariants

Only a matching steering claim can return an undelivered item to the queue. A failed release records non-delivery for recovery. Queue order and cancellation also cover pending releases.

Pending turn revisions and queue ordering are shared across reconnects. Cancellation and steering apply to the selected session turn.

## In-process state

Per-session workers and replay buffers use the existing queue and stream locks.

## Tests

Run `go test ./internal/chatsession/...` from `server/`.
