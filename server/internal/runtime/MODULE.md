# Agent runtime

## Context

Sandbox and execution.

## Responsibilities

Prepare Agent configuration directories, prompts, handoffs, model bindings, login details and repository credentials for sessions.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

The [Agent backend seam](api/SEAM.md) defines adapters. The engine uses the pure `api.Prompt` builder. Session code uses the launch configuration helpers.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `chatsession`
- `modelconfig`
- `workspacechanges`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Configuration is derived from the selected Agent and the session inputs. Workflow state belongs to Run and ChatSession.

## In-process state

The adapter registry and Codex login coordination are local to the process. SoloFlow owns sandbox lifecycle and turn execution.

## Tests

Run `go test ./internal/runtime/...` from `server/`.
