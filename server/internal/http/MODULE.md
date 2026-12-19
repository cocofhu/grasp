# HTTP entry points

## Context

HTTP entry points.

## Responsibilities

Mount REST, browser, embedded preview and WebSocket routes and translate domain values for the transport.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

Router supplies route groups and middleware. Handlers use the bound module readers and HTTP adapters.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `agentcatalog`
- `artifact`
- `audit`
- `browser`
- `chatsession`
- `conversation`
- `conversationops`
- `credential`
- `identity`
- `installation`
- `mcp`
- `modelconfig`
- `notification`
- `onboarding`
- `preview`
- `projects`
- `reference`
- `reporting`
- `repositories`
- `sandbox`
- `sandboxops`
- `share`
- `workspacechanges`
<!-- END GENERATED: allowed dependencies -->

## Invariants

The router separates preview hosts from the main application. Embed tickets and drawer credentials bind access to one session. The sandbox desktop route checks the authenticated project owner.

## In-process state

Sessions and live stream connections remain attached to their owning registries.

## Tests

Run `go test ./internal/router/... ./internal/handlers/...` from `server/`.
