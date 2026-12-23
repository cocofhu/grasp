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

`cmd/grasp` wires the application. `internal/serverschema` collects the schema declarations for startup.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `agentcatalog`
- `artifact`
- `audit`
- `browser`
- `changes`
- `codexlogin`
- `conversation`
- `conversationops`
- `credential`
- `gateway`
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
- `turnqueue`
<!-- END GENERATED: allowed dependencies -->

## Invariants

The [schema registry](../../internal/serverschema/schema.go) collects the tables declared by each owning module. A fresh installation creates them and runs the identity and installation seeds. Restart verifies the stored schema and the database catalog.

## In-process state

The composition root initializes services and shutdown coordination for the server process.

## Tests

Run `go test ./cmd/... ./internal/serverschema/...` from the repository root.
