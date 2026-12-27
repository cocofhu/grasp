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

The Runner listener builds a separate Gin engine for tool RPCs and the optional pinned reference reader. Only the public router mounts browser, administrative and preview routes.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `agentcatalog`
- `audit`
- `browser`
- `conversation`
- `conversationops`
- `credential`
- `gateway`
- `identity`
- `installation`
- `mcp`
- `modelconfig`
- `notification`
- `onboarding`
- `preview`
- `projects`
- `reporting`
- `repositories`
- `sandbox`
- `sandboxops`
- `tokenledger`
- `turnqueue`
<!-- END GENERATED: allowed dependencies -->

## Invariants

The router separates preview hosts from the main application. Page Harness supplies the optional drawer handlers and authentication middleware. The sandbox desktop route checks the authenticated project owner.

## In-process state

Sessions and live stream connections remain attached to their owning registries.

## Tests

Run `go test ./plugins/http/router/... ./plugins/http/handlers/...` from the repository root.
