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

The MCP host exposes its tool registry, request scopes, and structured tool results. See the [tool seam](../api/SEAM.md). The [generated tool bindings](tools_gen.go) pass the selected providers their inputs. The host verifies each invocation and identifies restricted scopes before dispatch.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `audit`
- `conversation`
<!-- END GENERATED: allowed dependencies -->

## Invariants

The [conversation tool provider](../../conversation/tools/interaction.go) parses question and form arguments. It reserves explicit question IDs per request and option IDs per question before generating missing IDs. Explicit duplicates fail before a reply is stored.

[PlatformTools](listed.go) describes the installed tools selected by the Agent for pre-prompt discovery. This list carries no authority. For live tool discovery and dispatch, the host passes the presented bearer to the [turn verifier](platform.go). It checks the current operation on every request. A transport session ID grants no access. A diagnostic scope retains ownership even after revocation. An empty grant set exposes no tools. The optional `list_handoff_targets` grant permits read-only discovery on the Runner endpoint for a verified turn. Local diagnostic scopes and embedded turns cannot use it. The `workspace_create` tool prepares code without starting an Agent. The independent `agent_handoff` grant lets an ordinary Runner turn queue a task by session ID or start a new chat by agent name. Explicit versions also require `share_artifact`. A new chat inherits the current workspace by default. The `isolated` mode also requires the workspace creation grant. The host serves English tool descriptions regardless of the browser locale. The receiving Agent uses its own grants and cannot read the original conversation through its history tool.

## In-process state

Tool factories register at composition time. Tool sessions hold their existing transport state for the current caller.

## Tests

Run `go test ./plugins/mcp/host/...` from the repository root.
