# Conversation history

## Context

Queries and onboarding.

## Responsibilities

Read conversation history for an authorized session, workflow context, or public embed.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

[New](module.go) provides the conversation-history, pinned-reference, and artifact-reference methods used by the MCP host. Solo uses the same module to build context preambles and render pinned user instructions.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `artifact`
- `mcp`
- `reference`
- `run`
- `sandbox`
- `solo`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Read authorization validates the current sandbox generation or the persisted Run before opening a reference. A cursor remains tied to the session, context, and snapshot. Reference providers produce the existing Solo, artifact, and GitHub read responses.

## In-process state

History reads persisted transcripts and current caller scope. The selected Reference provider is bound when the reader is constructed.

## Tests

Run `go test ./internal/history/... ./internal/handlers` from `server/`. The [Solo context golden tests](../soloflow/session/solo_context_golden_test.go) also exercise the shared rendering and attached references.
