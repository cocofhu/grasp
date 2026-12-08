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
- `credential`
- `engine`
- `history`
- `http`
- `identity`
- `inbox`
- `lifecycle`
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
- `sshgateway`
- `tokenledger`
- `visitmodel`
- `workflow`
- `workspace`
- `workspacechanges`
<!-- END GENERATED: allowed dependencies -->

## Invariants

The ordered schema registry preserves existing migration positions. Production wiring selects the existing feature and tool projections.

## In-process state

The composition root initializes services and shutdown coordination for the server process.

## Tests

Run `go test ./cmd/... ./internal/serverschema/...` from `server/`.
