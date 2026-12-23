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

The MCP host exposes its tool registry, request scopes, and structured tool results. See the [tool seam](../api/SEAM.md). The [artifact store](artifact_store.go) and [file adapter](artifact_files.go) compose the owning module’s contracts.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `audit`
- `conversation`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Before dispatch, the host verifies the live session token and current tool grant. An empty grant set exposes no tools. The `workspace_create` tool prepares code without starting an Agent. The `agent_handoff` tool opens a new conversation and sends one short task immediately. The call inherits the current workspace by default. The `isolated` mode also requires the workspace creation grant. The host serves English tool descriptions regardless of the browser locale. The receiving Agent uses its own grants and cannot read the original conversation through its history tool.

## In-process state

Tool factories register at composition time. Tool sessions hold their existing transport state for the current caller.

## Tests

Run `go test ./plugins/mcp/host/...` from the repository root.
