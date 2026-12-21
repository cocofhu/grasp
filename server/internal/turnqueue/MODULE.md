# Turn queue

## Context

Conversation and sessions.

## Responsibilities

Coordinate pending chat turns, steering, cancellation, and reconnectable event streams. The [queue schema](schema/tables.go) owns pending turns and receipts. The queue invokes delivery callbacks supplied by the chat application.

For queues configured with snapshot persistence, save each edit and the start marker before publishing or dispatching it. A failed edit leaves the previous queue visible. If COMMIT fails after the statements succeed, verify the ordered snapshot before acknowledging it.

PostgreSQL editors take a transaction-scoped advisory lock for the session before reading the FIFO. This also serializes two first submissions when there are no rows to lock. A superseded worker discards its saved expectation only after becoming idle. Its next submission must still verify that the durable queue is empty.

Each submission receipt identifies a turn by its session and client request ID. The receipt survives queue removal, so a client can retry after losing the acknowledgement. A steering attempt with an unknown delivery outcome must never be replayed as a separate turn.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `ChatPendingTurn`
- `ChatReceipt`
<!-- END GENERATED: owned tables -->

## Public API

`PendingStore.Depths` reads active and waiting counts for the requested sessions in one query. `ReadQueue` reads one session in delivery order and can omit payloads for change detection. Neither operation updates the writer's expected snapshot.

The session, pending queue, and stream types expose the current turn state to the conversation service. For an MCP handoff, `PendingStore.SaveFirst` writes the first turn and receipt in the caller’s conversation creation transaction. The worker restores that turn only after commit.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
None.
<!-- END GENERATED: allowed dependencies -->

## Invariants

Only a matching steering claim can return an undelivered item to the queue. A failed release records non-delivery for recovery. Queue order and cancellation also cover pending releases.

When a waiting input already has a transcript row, `PendingStore.Save` calls the owner's discard hook in the FIFO transaction. Removing a waiter and marking its input stopped succeed or roll back together. A live worker finalizes its active turn. When clearing a queue before recovery, the owner can identify an active turn that never reached the Agent and settle it in the same transaction.

`CheckpointActive` persists a replacement for the current turn under the queue lock. A failed write leaves the active item unchanged. A successful checkpoint survives subsequent queue edits.

`PendingStore.StartedByID` reads only the requested IDs and start flags for one session. A present false value identifies a waiter. A failed read cannot establish absence.

`PendingStore.WaitingSessions` selects only session IDs whose first turn has not started. Recovery checks the full snapshot when claiming a queue. A failed claim leaves an idle queue expecting an empty snapshot for its next admission.

On supported local filesystems the worker holds an advisory lock keyed by its unique claim from before activation until the terminal write. A process exit releases the lock but leaves its marker. The periodic scan checks only remote active heads. A missing marker, an unreadable lock or a live owner cannot authorize takeover. A replacement retires the abandoned marker after the queue transaction succeeds.

Claiming a queue changes ownership before publication. A waiter stays unstarted until the pump activates it, so a withdrawal during publication still runs the discard hook. A turn marked by `ResumingTurn` keeps its started flag while the worker reconnects or saves an existing result.

Pending turn revisions and queue ordering are shared across reconnects. Cancellation and steering apply to the selected session turn.

## In-process state

Per-session workers and replay buffers use the existing queue and stream locks.

## Tests

Run `go test ./internal/turnqueue/...` from `server/`.
