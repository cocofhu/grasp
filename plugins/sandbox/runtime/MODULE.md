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

The [session launcher](../manager/launch.go) checks the generated coding tool capabilities before preparing the selected backend and its configuration.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `conversation`
- `gateway`
- `modelconfig`
- `turnqueue`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Each conversation uses its selected Agent and model configuration. The project holds the shared sandbox and repository bindings. The [ACP serializer](acp_config.go) includes an explicit empty environment for the local platform command so native clients retain its declaration without receiving a platform credential.

## In-process state

The launcher checks the selected coding tools before resolving credentials. Codex login coordination is local to the process. ConversationOps coordinates turns and SandboxOps manages the project sandbox.

## Tests

Run `go test ./plugins/sandbox/runtime/...` from the repository root.
