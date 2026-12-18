# Solo flow

## Context

Solo and sessions.

## Responsibilities

The session service resolves a folder and workspace, selects an Agent and creates an empty conversation. The folder owns the sandbox. Each chat binds its own worker, working directory, credentials, model, and revocable tool token. Closing a chat leaves the sandbox and other conversations intact.

One FIFO and one worker process a conversation’s turns. The chat queue stores the user request ID and receipt atomically. An in-flight submission reserves its ID before waiting on the resident or resolving references. A receipt query reports unknown until the queue accepts or rejects it. After reconnection an unchanged retry uses the same ID, even when the first receipt query reported no record.

A successful resumed turn consumes only the context reset associated with its saved user input. Closing revokes tool access immediately. A conversation remains in the stopping state until the sandbox acknowledges worker release. The next recovery sweep or an explicit retry continues the same release. A stale request cannot stop a newer chat incarnation.

The proposal service handles manual and MCP requests. It validates the source conversation, owner and current grants, freezes reviewed fields with a version check and checkpoints workspace preparation. The resulting session remains empty until the user sends a message. Partial workspace preparation never starts a chat.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

The browser and preview drawer use the same authenticated turn and cancellation operations. The browser also exposes proposals and receipt lookup. The [session service](session/sandbox_solo_session.go) and [confirmation service](session/confirm.go) call storage through the Solo module.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `agentcatalog`
- `artifact`
- `chatcmd`
- `chatsession`
- `folders`
- `history`
- `modelconfig`
- `project`
- `reference`
- `reporting`
- `runtime`
- `sandbox`
- `sandboxops`
- `solo`
- `workspacechanges`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Creation and sending have separate idempotency keys. An uncertain submission retains its draft. Preparation never forwards the source transcript, attachments, terminal output or a platform prompt. Retrying a partial preparation only retries failed repositories. Concurrent conversations in the same folder can run independently.

## In-process state

The live chat tracks the current turn phase and attached Sandbox.
After the listener is available, `RecoveryProcess` probes the existing guests
and restores queued turns when the recovery context remains active. The
periodic recovery loop then checks guests every 30 seconds under the same
lifetime.

## Tests

Run `go test ./internal/soloflow/...` from `server/`.
