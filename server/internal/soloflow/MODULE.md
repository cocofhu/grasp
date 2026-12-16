# Solo flow

## Context

Solo and sessions.

## Responsibilities

Solo flow submits and executes turns on the queue shared by a Solo session's browser, embedded drawer and public conversation entry points. The Solo record owner checks session ownership and supplies the current session. Each entry point reaches the same `chatsession` FIFO, worker and replay stream.

Queue edits work with the existing worker, if one is present. Reorder on a cold session succeeds. Removing or steering a missing waiting item preserves the existing error. Cancellation of a shared conversation compares the turn identity in the same queue transition that cancels it.

The Solo runtime owns worker registration and recovery. `chatsession` owns FIFO order, revision, transitions and persistence. The live chat owns the turn phase and Sandbox ID. Agent cancellation and steering use the current backend through the same resident and retain the original lock scope.

Queued payloads use the existing `solo` persistence scope and retain their field names and omission rules. The queue contract tests cover browser and drawer responses, shared ordering, cancellation, and the interrupted terminal event.

Submission reloads the owned session under the existing resident lock when a Sandbox is attached. The flow checks session status, normalizes and checks content, prepares any command and references, and enqueues on the existing worker. The queue reports its pending count at admission.

Workspace and drawer clients can query up to 32 acknowledged turn IDs on the session read. The flow checks ownership, snapshots the FIFO before reading saved status and reports unknown during recovery. The recovery loop retries incomplete scans and interrupted turns without a browser connection.

Workflow delivery uses independent durable receipts. The session read scopes them by run and session without triggering recovery. Pending scheduler inputs only fill missing receipts. A failed startup scan gates admission for that store until it recovers, and does not wake unrelated residents.

Before an ordinary Solo steering attempt reaches the Agent, the queue saves the active turn ID on the waiting payload. A restored marker means the delivery may already have happened. Recovery skips that item to avoid running the same input twice. It continues to restore unrelated waiters.

Execution uses the worker context. Context-changing commands take the original separate path. For other turns, the flow calls the record owner to save the user message, prepares the resident and prompt, tracks workspace changes around the Agent call, and saves the result. The resident and record owners supply the existing resources and writes. Interrupted turns retain the partial reply and the original terminal status.

At startup the runtime records which queues were left by the previous process. While a resident recovers, the restore lock protects its saved queue from a new submission. Subscription first captures the stored session and then emits the current queue state, the requested replay and live updates. Public preview projects the existing active turn and pending items from the same worker.

The Solo record owner keeps context changes and reference queries. History and Reference render the existing projections. Reporting reads usage and the Run owner's linked workflow runs in a single read-only transaction.

Lifecycle operations use the existing owned session record. Stop and resume persist their original conditional transition before publishing and starting work. Wake uses the shared resident's recovery lock. Close cancels the same queue and releases its resident. Restart records the next session state before opening a fresh resident.

Model settings update the next turn's choice. The worker applies a route before running a new turn. The shared Sandbox owner supplies the existing client, switching state and locks. The flow saves the handoff obligation, detaches the old client, switches and reconnects the tool, and persists the route before installing it. A failure keeps the original rollback sequence. The same transaction saves the Sandbox endpoint and Solo obligation.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

Workspace, drawer, and public entry points submit work through the same Solo flow.

Solo and workflow submissions correlate a composer UUID with a server turn ID. Workflow replies use the existing idempotency header when present and otherwise use the submitted UUID. Only the server turn ID identifies the target of a stop request.

A failed steering reservation never contacts the Agent. An explicit decline keeps the input pending. Online retry retains the attempt ID, and restart requeues only inputs with durable evidence of non-delivery.

Workflow clients can send `X-Workflow-Visit` on submission and cancellation and `X-Workflow-Turn` on cancellation. A stale target is rejected. After a lost enqueue acknowledgement the queue checks the saved receipt by ID. A confirmed steering delivery keeps the active turn ID so recovery can finish settlement without sending the input again.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `agentcatalog`
- `artifact`
- `chatcmd`
- `chatsession`
- `history`
- `mcp`
- `modelconfig`
- `project`
- `reference`
- `reporting`
- `run`
- `runtime`
- `sandbox`
- `sandboxops`
- `solo`
- `workspacechanges`
<!-- END GENERATED: allowed dependencies -->

## Invariants

The queue retains its FIFO, single worker, and original cancellation and recovery rules.

The [model route unit of work](resident_route_records.go) updates the
[Sandbox route](../sandbox/api/solo_route.go) before the
[Solo handoff flag](../solo/api/model_handoff.go) in one transaction. The
independent handoff flag is written before the old client disconnects. If the
transaction fails, the route switch attempts to reconnect the previous client.

## In-process state

The live chat tracks the current turn phase and attached Sandbox.
After the listener is available, `RecoveryProcess` probes the existing guests
and restores queued turns when the recovery context remains active. The
periodic recovery loop then checks guests every 30 seconds under the same
lifetime.

## Tests

Run `go test ./internal/soloflow/...` from `server/`.
