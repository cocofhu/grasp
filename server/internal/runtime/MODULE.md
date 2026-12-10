# Agent runtime

## Context

Sandbox and execution.

## Responsibilities

Run Agent turns, prepare their sandbox environments, and restore execution sessions.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

The [Agent backend seam](api/SEAM.md) defines adapters. Runtime supplies the shared execution and session interfaces.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `chatcmd`
- `chatsession`
- `handoff`
- `mcp`
- `modelconfig`
- `nodereg`
- `sandbox`
- `workspacechanges`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Model routing and sandbox preparation use the existing run or session context. Recovery preserves the selected backend and execution scope.

## In-process state

A provider manages its live sessions and operations with the existing runtime coordination.

## Tests

Run `go test ./internal/runtime/...` from `server/`.
