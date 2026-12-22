# Conversation history

## Context

Queries and onboarding.

## Responsibilities

Read an authorized conversation’s history and the references explicitly attached to its messages. [Conversation](../../plugins/conversation/records/api/transcript) owns the live binding check, snapshot queries and saved references. History validates cursors, enforces response budgets and renders the result.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

[New](module.go) provides the conversation-history, pinned-reference, and artifact-reference methods used by the MCP host. Conversation uses the same module to build context preambles and render pinned user instructions.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `conversation`
- `mcp`
- `reference`
- `sandbox`
<!-- END GENERATED: allowed dependencies -->

## Invariants

The live session binding must match the stored conversation, sandbox and Agent. A history cursor stays bound to its session, context and snapshot. Each reference provider checks the requested session, artifact or GitHub item against the attached reference.

## In-process state

History reads persisted transcripts and current caller scope. The selected Reference provider is bound when the reader is constructed.

## Tests

Run `go test ./internal/history/... ./internal/handlers` from the repository root. The [Conversation context golden tests](../conversationops/session/conversation_context_golden_test.go) also exercise the shared rendering and attached references.
