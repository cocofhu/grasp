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

The MCP host exposes its tool registry, request scopes, and structured tool results. See the [tool seam](../api/SEAM.md). The [storage and delivery interfaces](../api/artifacts.go) and [scope binding](file_tools.go) supply the selected [artifact tools](../../artifact/tools/actions.go) with session-scoped services.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `audit`
- `conversation`
<!-- END GENERATED: allowed dependencies -->

## Invariants

The [conversation tool provider](../../conversation/tools/interaction.go) parses question and form arguments. It reserves explicit question IDs per request and option IDs per question before generating missing IDs. Explicit duplicates fail before a reply is stored.

Before dispatch, the host verifies the live session token and current tool grant. An empty grant set exposes no tools. The `workspace_create` tool prepares code without starting an Agent. The `agent_handoff` tool opens a new conversation and sends one short task immediately. The call inherits the current workspace by default. The `isolated` mode also requires the workspace creation grant. The host serves English tool descriptions regardless of the browser locale. The receiving Agent uses its own grants and cannot read the original conversation through its history tool.

## In-process state

Tool factories register at composition time. Tool sessions hold their existing transport state for the current caller.

## Tests

Run `go test ./plugins/mcp/host/...` from the repository root.
