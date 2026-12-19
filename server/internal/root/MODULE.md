# Composition root

## Context

Server assembly.

## Responsibilities

Assemble the production server, schema registry, diagnostic tools, and code generation commands.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

`cmd/server` wires the application. `internal/serverschema` collects the schema declarations for startup.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `agentcatalog`
- `artifact`
- `audit`
- `browser`
- `codexlogin`
- `conversation`
- `conversationops`
- `credential`
- `history`
- `http`
- `identity`
- `installation`
- `lifecycle`
- `mcp`
- `modelconfig`
- `notification`
- `onboarding`
- `preview`
- `projects`
- `reference`
- `reporting`
- `repositories`
- `runtime`
- `sandbox`
- `sandboxops`
- `share`
- `sshgateway`
- `tokenledger`
- `workspacechanges`
<!-- END GENERATED: allowed dependencies -->

## Invariants

The ordered schema registry preserves existing migration positions. Production wiring selects the existing feature and tool projections.

## In-process state

The composition root initializes services and shutdown coordination for the server process.

## Tests

Run `go test ./cmd/... ./internal/serverschema/...` from `server/`.
