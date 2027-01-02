# Conversation

## Context

Conversation and sessions.

## Responsibilities

The server assigns the `conversation-team-` namespace when publishing a shared chat. Existing IDs remain private. Grants restrict shared reads by both project and execution owner before pagination. Each shared message records its authenticated sender at admission. The stable owner remains the execution account.

The record store scopes queries and conditional writes by the session owner. The stored UserID is the stable local account key. The [catalog relation](internal/store/session_access.go) exposes only ID and title for the requested owner, including retained history and excluding internal sessions. Consumers can join it within a transaction without inspecting the session table.

The record store owns session identity, membership in a project and workspace, environment key provenance, selected and applied model settings, messages, attachments, and creation keys. Pagination keeps a turn together. A pinned reference reads through the committed message sequence of its anchor. In-progress deliveries become visible to references only when the reply receives its final sequence. Recovery links a reply to its user message by turn ID and marks unfinished replies interrupted without losing files already delivered. The opening model records the initial choice. The current model selects the next turn. The applied model identifies the running operation during recovery. An empty selection uses the primary model.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `Conversation`
- `ConversationAttachment`
- `ConversationCreationKey`
- `ConversationMessage`
<!-- END GENERATED: owned tables -->

## Public API

[Storage operations](api/storage/records.go) expose session reads, writes and idempotent creation. [Turn data](api/turn/data.go) records prompt inputs and results. [Transcript queries](api/transcript/history.go) scope history and reference reads to an authorized session. `CountActiveForPlatform` counts starting sessions and running sessions whose IDs occur in the supplied subquery. Conversation flow owns the queue, worker and side chat operations. The project service owns workspace preparation. `LockHandoffSource` checks a chat, version and resident under a row lock during side chat creation or message admission. [ChatGroup](internal/store/chat_group.go) keeps shared and private conversations separate.

Conversation owns the [history payload](api/message/history.go), [delivered file snapshot](api/attachments/snapshot.go) and [reference lookup contract](api/chatref/reference_service.go). These records and their JSON shapes remain available when the Artifact or Reference plugin is omitted.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `tokenledger`
<!-- END GENERATED: allowed dependencies -->

## Invariants

[FinalReply](internal/store/turns.go) reads a committed terminal assistant row by session and original turn. Its stable reply ID and archived completion identify the receipt. The transcript transaction also saves usage fields and advances the history revision. An unset tool placeholder cannot acknowledge delivery.

[Chat admission](internal/store/admission.go) persists a queued user message. Only the FIFO exposes waiting inputs. Transcript pages, reference grants and context reconstruction exclude them. Under the execution claim, the worker publishes that row in execution order with the current context and pinned references. A context command becomes a system marker. Withdrawing or joining an input removes its queued row and retains the receipt. An accepted steer keeps its attachments with the active turn.

Context commands lock the session and check the active turn's claim in the same transaction that writes the reset and transcript marker. A reopened session can have the same ID as a retired worker's session.

Only the account owner may read a session. Each session has its own revocable chat binding. Lifecycle writes compare the binding version. While closing a chat, tool grants are revoked and the saved binding remains available for cleanup retries. Deleting a session leaves only the digest of its creation key so a replay cannot reclaim the former artifact namespace. Deleting a workspace retains its conversation history as read-only unless the user explicitly chooses to delete those conversations too.

The conversation records its [title state](api/sessionstate/status.go). A conversation created without an explicit title starts with a pending title. Its first published text provides the provisional title. While naming is in progress, collaboration tools show the Agent name. The first usable native title from the current binding or an explicit edit fixes the title. The [title rules](api/turn/titles.go) exclude echoes of the published text, expanded input and saved first sentence. Settlement rechecks the locked title on replay.

Session creation assigns a built-in avatar shape and color. Replaying the creation key returns the stored session, including later avatar edits. Title and avatar updates are independent. The store updates both avatar fields together and scopes the write to the owner and a live workspace.

## In-process state

The record store has no independent goroutines.

## Tests

Run `go test ./plugins/conversation/records/...` from the repository root.

## Workspace checkout receipts

A main chat with automatic placement claims the prepared task workspace inside the transaction that inserts its first conversation. The workspace lock serializes that check across accounts. A later main chat prepares a new checkout outside the transaction. Side chats bypass this check and keep their parent’s directory.

An isolated checkout reserves the owner-scoped creation key and the full input digest in the same transaction as the workspace. Matching retries can complete it after a restart. Publication binds the session ID and clears the pending digest atomically. Deletion leaves both values empty and permanently consumes the key.
