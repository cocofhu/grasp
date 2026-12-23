# Agent runtime

## Context

Sandbox and execution.

## Responsibilities

Prepare Agent configuration directories, model bindings, login details and repository credentials for sessions.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

The [Agent backend seam](api/SEAM.md) defines adapter contracts. Session services use the launch helpers to prepare the selected backend and its configuration.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `conversation`
- `gateway`
- `modelconfig`
- `turnqueue`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Each conversation uses its selected Agent and model configuration. The project holds the shared sandbox and repository bindings.

## In-process state

Backend registration and Codex login coordination are local to the process. ConversationOps coordinates turns and SandboxOps manages the project sandbox.

## Tests

Run `go test ./plugins/sandbox/runtime/...` from the repository root.
