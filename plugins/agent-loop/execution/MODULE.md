# Conversation operations

## Context

Conversation and sessions.

## Responsibilities

The session service resolves a project and workspace, selects an Agent and creates an empty conversation. The project owns the sandbox. Each chat binds its own Worker, working directory, provider credentials and model. Closing one chat leaves its siblings intact.

[Binding lookup](session/bindings.go) checks membership, the running resident, pending chat releases and the current Agent. History receives the identifiers and chat version needed to recheck the binding.

[Dispatch](session/turn_dispatch.go) issues a grant after the original Worker checkpoint. [Turn authorization](session/platform_access.go) rechecks the project and Chat across a Gateway inspection. The pool-qualified instance and current launch must match the original operation. A reconnect can replace the connection without changing the launch. Discovery and execution use the intersection of issued tools and current Agent grants. Provider checks and approvals still apply.

The [session service](session/service.go) wires together three independent use cases.

- [Model selection](selection/resolver.go) validates initial settings and changes to the next turn against read-only catalog data. Live reasoning options only apply to the selected chat and model.
- [References](references/service.go) checks session membership, pins user selections, and renders the context for a turn.
- [Handoff](handoff/tools.go) accepts an explicit task and either an existing session ID or a named Agent. The [session service](session/workspace_tools.go) rechecks the source token and grants for both tools. An isolated handoff looks up an existing receipt before validating the Agent and model for a new checkout. [Admission](handoff/admission.go) commits the first turn with the receiving conversation.

The [action reader](session/action_receipts.go) tracks external dispatches on the original operation. The adapter supplies an explicit action kind and call ID. Neither a tool title nor a shell command identifies a dispatch. An interrupted transport first follows the normal operation resume path. At retirement, the reader checks missing receipts in a read-only snapshot of the same Worker generation and operation, including results after the process exit event. It preserves the first matching tool result and treats a bare failure as inconclusive. A queue snapshot exposes only the unresolved IDs, action kinds, retired turn ID and count. The [owner decision](session/action_review.go) releases or discards the held queue without executing the external call.

One FIFO and one worker process a conversation’s turns. Ordinary Chat submissions return HTTP 202 after the queued user message, FIFO entry and receipt commit together. A retry can also return the committed receipt. Inline steering keeps its HTTP 200 delivery result. An in-flight submission reserves its ID before waiting on the resident or resolving references. A receipt query reports unknown until the queue accepts or rejects it. After reconnection an unchanged retry uses the same ID, even when the first receipt query reported no record.

A successful resumed turn consumes only the context reset associated with its saved user input. Closing revokes tool access immediately. A conversation remains in the closing state until the sandbox acknowledges worker release. The next recovery sweep or an explicit retry continues the same release. A stale request cannot stop a newer chat incarnation.

Manual session creation opens an empty conversation. An authorized MCP `agent_handoff` call queues one task. An [existing chat](session/handoff_existing.go) retains its own workspace, configuration, credentials and FIFO order. A busy peer receives only the source operation identity and proposed input for admission. The owner checks the active grant, both chats, workspaces and target routing before committing the receipt, queued user input and optional version grants. A pending action review blocks admission.

A named recipient starts a new chat. With `inherit` it uses the source chat’s actual workspace, including an isolated copy. With `isolated` it receives a new snapshot of that workspace under the same task. Both `workspace_create` and `agent_handoff` grants are required for a copy. Handoffs reject explicit workspace IDs. The service rechecks the source token and grants after checkout. If the workspace is unavailable, the receiving Agent cannot start.

The browser receives a `workspace_changed` event to refresh its own workspace and session lists. A notification opens the new conversation, where the owner can cancel the task. The caller receives the workspace and target identifiers without waiting for a reply. Users can still read conversations from deleted workspaces unless they chose to remove the history as well. Those conversations cannot start a worker.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

The workspace removal preview returns the IDs, workspace IDs and titles of every selected conversation owned by the caller, across all statuses and beyond the sidebar page limit.

The browser and preview drawer use the same authenticated turn and cancellation operations. Each ordinary enqueue returns a server-assigned message ID. The browser also supports receipt lookup by client request ID. The chat socket honors an event sequence only when the supplied stream ID matches its current stream. The transcript endpoint always returns a page of messages and a history cursor can only address the caller’s own conversation. The [creation and turn inputs](api/inputs.go) are shared by HTTP and handoff. The session service writes records through the Conversation module.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `agentcatalog`
- `chatcmd`
- `conversation`
- `gateway`
- `history`
- `installation`
- `modelconfig`
- `projects`
- `repositories`
- `runtime`
- `sandbox`
- `sandboxops`
- `tokenledger`
- `turnqueue`
<!-- END GENERATED: allowed dependencies -->

## Invariants

A worker must own the saved turn before it can persist input, dispatch to the agent or settle the result. Recovery can replace that claim. The previous worker then stops without changing the new owner’s transcript. Recovery clears a stale queue only if the saved entries still match the snapshot it inspected.

Startup and periodic sweeps discover waiting queues and expired active heads. Discovery skips busy local workers. Every entry must decode and match its stored ID. A started head requires a matching expired database lease, checked again under the transaction lock. A new owner takes a new epoch. Missing ownership evidence defers the session. A worker that loses its claim stops observing the operation without issuing a native cancellation. Controllers share the payload store and use primary database time to decide when a lease expires.

Ordinary prompts retain a durable `Preparing` marker through sandbox startup. A replacement worker checks cancellation and the transcript after acquiring the queue. It can finish preparing a saved input until the dispatch checkpoint clears the marker. It never replays a dispatched prompt. Turn status reads the persisted queue before the transcript so every controller sees acknowledged waiters and a terminal reply takes precedence.

The initial handoff in a new chat stays first until it starts or is withdrawn. Its stored context ID marks the input as awaiting dispatch, even while the worker prepares the sandbox. The worker clears this marker in a durable active checkpoint before calling the agent. Recovery can restart preparation for an unfinished input with the marker. After the checkpoint, it only reconnects or settles the existing operation. Losing the first WebSocket after sending a prompt switches the live worker to observation of that same operation. [Recovery](session/turn_stream.go) rebuilds the answer and event history from the confirmed prefix, then requests the suffix from the original operation. The reader buffers gaps and drops repeated positions before updating either projection. A stalled gap closes the observation and retries from the same confirmed position.

[Final delivery](session/turn_delivery.go) keeps the original head until the Worker confirms release or its supervisor proves the original process is gone. The terminal assistant row and its numbered completion form the receipt in the same transaction. Read it by tenant, session and turn after commit. An admission, intermediate tool write or storage failure without that completion does not qualify. The usage ledger already deduplicates by session, source and original operation. Receipt checks never enter the usage reporter.

A Server taking an expired head with a committed receipt claims it for confirmation only. It uses the original Worker generation and a new lease epoch. The old reader cannot cancel or acknowledge the new activation. No browser, new sweep or Redis receipt is involved. The dispatch checkpoint pins Chat ID, sandbox launch and Worker generation, including Runner boot ID. The original Worker can replay the suffix or confirm a release. A validated change of launch or a signed supervisor report of process loss retires an already committed answer. Without a complete result, the owner saves an interrupted reply with its confirmed prefix. Repeated inconclusive observations over a lease window yield the local claim and retain the FIFO for normal takeover. Closing the chat explicitly releases the binding. The normal fenced retirement still freezes waiters when an external action needs review.

Redis, the replay prefix and live subscribers retain every numbered frame. [Saved history](../internal/acpchunk/event_log.go) joins consecutive plain text chunks for the same operation, agent session and chunk kind. A joined text frame omits `turnSeq`. Tool updates, steering, completion and frames with extra fields retain their original envelopes. Recovery always uses the confirmed source position, independent of the saved frame count.

An MCP request ID is scoped to its source conversation and tool. If omitted, identical inputs deduplicate by content. Both modes reserve the same source key for the full request digest, including destination, prompt and exact versions. The target FIFO retains the receipt for an existing chat. A retry reads that receipt without replaying grants. When a handoff creates a workspace, the workspace request also binds that digest before checkout. Direct handoffs check for a prior workspace reservation inside the admission transaction. The [session publication transaction](session/records.go) rechecks the workspace, locks the source conversation and writes the new conversation, creation key, first user message, FIFO entry and receipt together. The FIFO entry identifies the stored input even when its context ID is empty. A worker restoring a waiting handoff reuses that row and dispatches the prompt once. Only the caller that commits its own session ID starts the receiving worker. A failed write leaves the session list unchanged. Startup recovery can load any committed first turn that has yet to run. The only content sent is the explicit prompt of up to 2,048 Unicode code points. Source history, references, attachments, and terminal output stay out of the handoff. The receiver’s reply stays in its own conversation. Concurrent conversations in the same project can run independently.

## In-process state

The live chat tracks the current turn phase and attached sandbox.

Session lists and details read queue depth from durable storage. A viewer
joining an idle local stream with a nonempty saved queue sees the saved
active input and waiters. The [observer](subscription.go) checks queue order,
history revision, session state and next-turn settings once a second for all viewers. A history
or lifecycle change triggers a browser refresh even when both snapshots are
empty. A change to the configuration, model, effort or service tier refreshes
the details alone. A confirmed deletion ends subscriptions with a terminal
queue snapshot. A failed read leaves the observer running.
It skips storage reads while a local pump is running
and stops after the last viewer leaves. A peer can replay confirmed output. Only the worker can commit an edit. A peer forwards new inputs, cancellation, close, reorder, withdrawal and steer requests
to the active worker through the queue store. A replaced or unreachable
worker gives the caller a conflict and the browser refreshes its view.

[Cancellation](session/cancel.go) checks access on every HTTP or WebSocket request. Retries carry the original server turn ID and control UUID across replicas. A completed turn returns its recorded state. A worker accepts a stop only for the addressed activation and preserves the FIFO tail. A peer can revoke a lone undispatched turn under its exact durable snapshot. Closing a session and deciding whether to discard a queue frozen for external action review remain separate operations.

The executing worker checks the original chat version and workspace lock when admitting a peer input. Close and startup cleanup preserve a live reply writer until it commits its terminal state.

Every HTTP submission, including an inline steer, requires a client-generated UUID. The tenant, session and UUID identify one receipt. Retry an interrupted submission with the original ID and content. The receipt remains authoritative after the queue drains or the worker changes.

An inline steer must respect the recorded handoff prompt before admission.
A conflict leaves no waiter or request receipt. Permanent deletion and
workspace retirement check for unfinished writers across all controllers
before changing files and again in the session transaction.

A partial model settings edit compares the saved selection and session
generation before writing. If another controller changed the selection,
the service validates the patch again using the new values. A restart
invalidates the edit.

The [queue runtime](runtime.go) serializes receipts, admission, cancellation of deferred work and recovery by session ID. A pending client request retains its reservation while references are prepared. The registry reclaims each lock after its final caller and reservation leave. Attachment storage, worker creation and handoff publication take place outside the shared registry and recovery metadata locks. A submitter releases the project recovery lock after reloading the session, before any reference lookup, attachment work or peer delivery. Admission rechecks the original chat ID, version and sandbox inside the write transaction. Startup reads queue heads. Later sweeps use indexed waiting heads and expired leases. Resident recovery checks only the deferred sessions of that resident. Only a failed enumeration holds all admissions. Each deferred session loads its own FIFO, and a missing payload defers that session until a later sweep can read it. If a deferred queue disappears between scans, the runtime confirms its absence under the session lock before admitting new work.

If the startup scan fails, new turns wait for a successful scan. A cancellation that commits during the retry takes precedence over its stale snapshot. Concurrent retries recheck the session under its lock before handing work to a worker.

After the listener is available, `RecoveryProcess` probes the existing guests
and restores queued turns when the recovery context remains active. The
periodic recovery loop then checks guests every 30 seconds under the same
lifetime.

## Tests

Run `go test -race ./plugins/agent-loop/execution/...` from the repository root. The [concurrency tests](runtime_concurrency_test.go) hold one session at a storage, transaction, worker or recovery boundary while another admits a message and reads its receipt.
