# Turn queue

## Context

Conversation and sessions.

## Queue edits

The [Agent Loop queue API](../../agent-loop/execution/api/queue.go) owns the chat HTTP payloads. A single edit takes the turn ID from the path. Reordering uses `ids`, and the response reports `ok` or `steer`. Callers of the retired workflow types should use these chat routes. The queue retains the steering outcome and the ordered items.

## Active turn replay

[CommitDelta](deltas.go) takes the saved turn ID and the Worker's one-based `turnSeq`. The owner checkpoints external actions before staging the projected envelope in Redis under the execution lock. The existing journal commits the position, lease epoch and subscription sequence without the body. Only this commit advances the confirmed prefix. A replacement lease on the same turn retains the original references. A missing field stops replay. Terminal compaction leaves the last position so a lagging active subscriber can drain the remaining events using their original sequences.

`Session.View` snapshots queue membership and steering marks. To resume an event stream, use the subscription cursor and committed deltas, including after ownership changes.

The live reader applies the same committed envelope that subscribers and the next owner receive. A retry at the same position returns the first commit. A later copy of the same external receipt advances the position with an empty session update, preserving the original tool result.

[TurnPrefix](deltas.go) returns that contiguous position and its original envelopes for local reconstruction. It does not publish to existing viewers. The chat WebSocket still uses `streamId` and `after` with the session-wide `seq`, which also orders control and file events. Each managed ACP frame includes `userMsgId` and `turnSeq`. A busy queue snapshot identifies the active turn and its last confirmed position. Neither cursor acknowledges terminal storage or browser rendering.

## Responsibilities

Coordinate pending chat turns, steering, cancellation, and reconnectable event streams. The [queue schema](schema/tables.go) owns pending turns, receipts and worker edit requests. The queue invokes delivery callbacks supplied by the chat application.

For queues configured with snapshot persistence, save each edit and the start marker before publishing or dispatching it. A transient write failure leaves the previous queue visible. A lost fence retires the stale local snapshot. If COMMIT fails after the statements succeed, verify the ordered snapshot before acknowledging it.

PostgreSQL editors take a transaction-scoped advisory lock for the session before reading the FIFO. This also serializes two first submissions when there are no rows to lock. A superseded worker discards its saved expectation only after becoming idle. Its next submission must still verify that the durable queue is empty.

The queue writer verifies the saved FIFO inside the edit transaction. It inserts new entries, deletes withdrawn entries and updates only changed columns. A reorder updates positions without rewriting unchanged payload files. The writer stages the new input and FIFO payloads before acquiring SQL locks. The admission guard saves the queued user row in the same transaction as the FIFO and the receipt. Unexpected row counts abort the edit.

Each submission attempt holds an independent SQL reservation with a renewable deadline. A receipt lookup checks for active preparations before reading the committed receipt. For a forwarded append the sender uploads the bytes to an isolated S3 archive and publishes its reference while the reservation is live. The worker verifies the payload, acquires its own reservation and rechecks the sender before admission.

Each [activation](capacity.go) reads the current `engine.max_concurrent_turns` after locking the tenant row. Activations and renewals take the execution lock first, then the tenant lock, even when the limit is zero. This keeps new starts from counting a slot as free while its renewal is committing. Only new starts check the live lease count. Lowering the limit leaves running turns intact. The database stores no active limit.

The [action review](action_review.go) uses the existing execution row for one tenant and session. A live claim can checkpoint delivered calls and their first result. Retirement releases capacity and atomically retains the unresolved call IDs, kinds and ordered waiter IDs. A nonempty review ID excludes that head from recovery and prevents admission, reorder, withdrawal and activation. A decision locks the same FIFO, compares the retired turn ID and checks every unstarted waiter before clearing the hold. Cancellation removes the corresponding inputs transactionally and keeps submission receipts. The execution row remains available for the next epoch.

The [action checkpoint](action_state.go) can contain multiple full receipts. The unsized `action_state` string maps to PostgreSQL `text` and MySQL `longtext`. Even individually small receipts can exceed the 65,535-byte MySQL `text` limit together. A failed write leaves the event unacknowledged. [Server database tests](action_capacity_test.go) compare each receipt after takeover and check the review and cleanup for both decisions.

Each submission receipt identifies a turn by its session and client request ID. The receipt survives queue removal, so a client can retry after losing the acknowledgement. A steering attempt with an unknown delivery outcome must never be replayed as a separate turn.

The owning Server stops its shared edit poller before storage shutdown. It waits for accepted edits to settle outside the queue and registration locks. A client disconnect cannot cancel delivery. If shutdown interrupts a claimed steer before an answer arrives, preserve the intent for recovery and report the edit as unconfirmed. A confirmed join still commits.

The bridge steer ID identifies the target operation and queued input. A matching live or replayed delivery event confirms the receipt even when the acknowledgement was lost. An ambiguous disconnect never promotes the input to a new turn.

An inline steer retains its delivery mode across restart. When the pump starts that input as a standalone turn, the activation transaction also records `next` in its existing receipt. Only an empty outcome for the same session, request and turn can change. A late edit can read that result even after the queue drains. Withdrawal alone leaves the receipt unconfirmed.

An inline steer addresses the activation that admitted the message. If
the activation changes, settle the original submission under the queue
edit lock. Read the durable input before the receipt. A waiting input
can return `queued`, a started one can return `next`, and a withdrawn
input with no prior decision stays unconfirmed. Never forward a late
steer to a different activation.

For an inline steer accepted by the running agent, the queue writer saves the decision in the same transaction that removes the waiter. The next queue edit carries the same decision if the transaction fails. The submitter also checks or saves the outcome independently of the HTTP connection. A duplicate waits briefly for the original result. An unresolved input still in the queue returns a retryable error. If recovery has retired the input without a confirmed outcome, the caller gets `steer_delivery_unknown` and the server never repeats the delivery.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `ChatCapacity`
- `ChatExecution`
- `ChatPendingTurn`
- `ChatQueueEdit`
- `ChatReceipt`
- `ChatReservation`
- `ChatStreamFrame`
<!-- END GENERATED: owned tables -->

## Public API

`PendingStore.StartedSessionIDs` supplies a one-column subquery for counting active conversations without reading queue payloads. `PendingStore.Depths` reads active and waiting counts for the requested sessions in one query. Busy sessions also load the latest control state in batches, checking the current execution lease. `ReadQueue` reads one session in delivery order and can omit payloads for change detection. Neither operation updates the writer's expected snapshot.

The session, pending queue, and stream types expose the current turn state to the conversation service. The current `send_message` tool appends an ordinary turn to the destination FIFO. Recovery must also accept a committed first turn and its receipt saved together with a new conversation by the earlier 6.0 handoff tool.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `conversation`
<!-- END GENERATED: allowed dependencies -->

## Invariants

The [platform grant](platform_access.go) is embedded in the active
`chat_executions` row. The current FIFO head supplies the Worker generation
and dispatch state. Issuance checks both rows in FIFO lock order, including
the claim, epoch and database clock. Only the digest, deadline and original
binding are stored. The caller receives the bearer after commit.

A live lease heartbeat extends an unexpired grant by five minutes. An
expired lease blocks calls until another controller takes over the same
operation with the same Worker. A new controller observes without issuing.
A cancellation checkpoint or a terminal transcript write clears the digest
and deadline in the same transaction. The retained binding bars reissue
until the head leaves. A new turn starts with no grant.

Only a matching steering claim can return an undelivered item to the queue. A failed release records non-delivery for recovery. Queue order and cancellation also cover pending releases.

When a waiting input already has a transcript row, `PendingStore.Save` calls the owner's discard hook in the FIFO transaction. Removing a waiter and marking its input stopped succeed or roll back together. A live worker finalizes its active turn. When clearing a queue before recovery, the owner can identify an active turn that never reached the Agent and settle it in the same transaction.

`CheckpointActive` persists a replacement for the current turn under the queue lock. A failed write leaves the active item unchanged. A successful checkpoint survives subsequent queue edits.

`PendingStore.StartedByID` reads only the requested IDs and start flags for one session. A present false value identifies a waiter. A failed read cannot establish absence.

`PendingStore.WaitingSessions` selects only session IDs whose first turn has not started. Recovery checks the full snapshot when claiming a queue. A failed claim leaves an idle queue expecting an empty snapshot for its next admission.

Each started head has a claim and a database execution lease. The owner renews the matching epoch on the primary database clock. If renewal fails or a fenced edit loses ownership, the local worker stops observing without sending a native cancellation or settling the peer's transcript. Recovery skips busy local workers, selects expired leases and rechecks the claim and FIFO in the takeover transaction. Missing execution rows and unreadable payloads defer recovery. S3 holds the payloads and transfer objects. The locked head carries the activation claim and digest, so ownership checks require only SQL.

`PendingStore.Abandoned` returns `ErrClaimMissing` if the observed claim disappears. The worker may have finished after the caller read the queue. Cancellation can proceed only after confirming the queue is empty and checking that same empty snapshot again in the transaction. An existing entry still requires its own ownership check.

Claiming a queue changes ownership before publication. A waiter stays unstarted until the pump activates it, so a withdrawal during publication still runs the discard hook. A turn marked by `ResumingTurn` keeps its started flag while the worker reconnects or saves an existing result.

A terminal event ends the subscription. The socket writer drains through that event within its write deadline, even when the event channel closes before the write completes. Ordinary unsubscribe still interrupts blocked writes.

Pending turn revisions and queue ordering are shared across reconnects. Cancellation and steering apply to the selected session turn.

[A stop](cancel.go) uses the tenant-scoped edit row as its receipt. Its key binds the session and control UUID. The row retains both original IDs, the observed activation and the decision until session deletion. A conflicting target is rejected. The primary key elects a single publisher and a conditional update admits delivery once before expiry. The worker checks the activation and turn again under the transition lock. An expired delivery stays rejected on retry. Only explicit close uses the worker edit that clears waiters.

## In-process state

Per-session workers and replay buffers use the existing queue and stream locks. Each controller shares one poller among active workers. It checks active claims even when the only item is the running prompt, so a peer can append an input or close a session.

A remote edit carries the operation, the active claim and IDs. An append also carries the transfer ID. On return, the sender retires the reservation before deleting its private S3 archive. Recovery retries deletion for expired transfers. Shared message objects live under a separate prefix.

The reply records a steering outcome or a known rejection code. Unknown failures leave delivery unconfirmed. Only a confirmed change of ownership permits rerouting after checking the request receipt. The owner reconstructs the admission guard and commits the user row, waiter and receipt together. A close cancels the addressed worker and leaves its claim in place through the last reply write. The worker takes it once, checks the claim and three-second start deadline under the mutation lock, and applies the normal fenced FIFO operation. A steer that has started can finish after the deadline. Callers remove completed or abandoned requests. A later submission removes crash leftovers older than one day. A replacement never replays a request for the previous claim.

## Tests

Run `go test ./plugins/conversation/queue/...` from the repository root.
