# Chat sessions

## Context

Solo and sessions.

## Responsibilities

Coordinate pending chat turns, steering, cancellation, and reconnectable event streams.

For queues configured with snapshot persistence, save each edit and the start marker before publishing or dispatching it. A failed edit leaves the previous queue visible. If COMMIT fails after the statements succeed, verify the ordered snapshot before acknowledging it.

Workflow receipts keep dispatch evidence separate from a user's stop request. A queued or preparing turn has not reached the Agent. Cancellation clears pending payloads and saves that evidence together. Recovery preserves uncertain steering attempts until their outcome is known.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `ChatPendingTurn`
- `ChatReceipt`
<!-- END GENERATED: owned tables -->

## Public API

The session, pending queue, and stream types expose the current turn state to workflow and Solo callers. For an MCP handoff, `PendingStore.SaveFirst` writes the first turn and receipt in the caller’s conversation creation transaction. The worker restores that turn only after commit.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
None.
<!-- END GENERATED: allowed dependencies -->

## Invariants

Only a matching steering claim can return an undelivered item to the queue. A failed release records non-delivery for recovery. Queue order and cancellation also cover pending releases.

When a waiting input already has a transcript row, `PendingStore.Save` calls the owner's discard hook in the FIFO transaction. Removing a waiter and marking its input stopped succeed or roll back together. A live worker finalizes its active turn. When clearing a queue before recovery, the owner can identify an active turn that never reached the Agent and settle it in the same transaction.

`CheckpointActive` persists a replacement for the current turn under the queue lock. A failed write leaves the active item unchanged. A successful checkpoint survives subsequent queue edits.

Pending turn revisions and queue ordering are shared across reconnects. Cancellation and steering apply to the selected session turn.

## In-process state

Per-session workers and replay buffers use the existing queue and stream locks.

## Tests

Run `go test ./internal/chatsession/...` from `server/`.
