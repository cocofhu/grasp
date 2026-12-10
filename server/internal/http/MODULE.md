# HTTP entry points

## Context

HTTP entry points.

## Responsibilities

Mount existing REST, browser, share, and WebSocket routes and translate domain values for the transport.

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
- `chatcmd`
- `chatsession`
- `credential`
- `engine`
- `identity`
- `inbox`
- `mcp`
- `modelconfig`
- `nodereg`
- `notification`
- `onboarding`
- `pagebridge`
- `preview`
- `project`
- `reference`
- `reporting`
- `run`
- `runtime`
- `sandbox`
- `sandboxops`
- `share`
- `solo`
- `soloflow`
- `visitmodel`
- `workflow`
- `workspace`
- `workspacechanges`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Authorization and origin checks remain on the existing entry points. Transport responses retain their existing field and error shapes.

## In-process state

Sessions and live stream connections remain attached to their owning registries.

## Tests

Run `go test ./internal/router/... ./internal/handlers/...` from `server/`.
