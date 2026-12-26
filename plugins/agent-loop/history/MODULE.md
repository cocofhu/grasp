# Conversation history

## Context

Queries and onboarding.

## Responsibilities

Read an authorized conversation’s history and the references explicitly attached to its messages. [Conversation](../../conversation/records/api/transcript) owns the live binding check, snapshot queries and saved references. History validates cursors, enforces response budgets and renders the result.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

[New](module.go) binds the transcript store to the live session lookup. [GetHistory](tool.go) supplies the Conversation tool with a handler that checks the bearer, parses [page arguments](../../conversation/api/historyargs/parse.go) into the [conversation request](../../conversation/records/api/message/history.go) and reads the authorized session. Attached references use a separate lookup. Conversation also uses this module to build context preambles and render pinned user instructions.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `conversation`
- `gateway`
- `mcp`
- `sandbox`
<!-- END GENERATED: allowed dependencies -->

## Invariants

The live session binding must match the stored conversation, sandbox and Agent. A history cursor stays bound to its session, context and snapshot. Each reference provider checks the requested session, artifact or GitHub item against the attached reference.

## In-process state

History reads persisted transcripts and current caller scope. The [project](../project.go) connects the selected Reference provider before tool installation. History reads do not require preview startup.

## Tests

Run `go test ./plugins/agent-loop ./plugins/agent-loop/history/... ./plugins/http/handlers` from the repository root. The [Conversation context golden tests](../execution/session/conversation_context_golden_test.go) also exercise the shared rendering and attached references.
