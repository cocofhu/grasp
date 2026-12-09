# MCP service

## Context

Artifacts, previews, and tools.

## Responsibilities

Serve built-in MCP tools through the existing structured and native transports.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

The MCP host exposes its tool registry, request scopes, and structured tool results. See the [tool seam](toolreg/api/SEAM.md). The [artifact store](artifact_store.go) and [file adapter](artifact_files.go) compose the owning module’s contracts.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `artifact`
- `pagebridge`
- `preview`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Scoped tool calls resolve their authorized active run, visit, or session before dispatch.

## In-process state

Tool factories register at composition time. Tool sessions hold their existing transport state for the current caller.

## Tests

Run `go test ./internal/mcp/...` from `server/`.
