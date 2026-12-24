# Composition root

## Context

Server assembly.

## Responsibilities

Read deployment configuration, project settings into typed plugin inputs, set up logging and assemble the server and schema registry. This module also owns the diagnostic tools and generators.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

`cmd/grasp` wires the application. `cmd/grasp/serverschema` collects the schema declarations for startup.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `agentcatalog`
- `artifact`
- `artifactdelivery`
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
- `pageharness`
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
- `tooling`
- `turnqueue`
- `web`
<!-- END GENERATED: allowed dependencies -->

## Invariants

The [schema registry](../../cmd/grasp/serverschema/schema.go) collects the tables declared by each owning module. A fresh installation creates them and runs the identity and installation seeds. Restart verifies the stored schema and the database catalog.

## In-process state

The composition root initializes services and shutdown coordination for the server process.

## Tests

Run `go test ./cmd/... ./cmd/grasp/serverschema/...` from the repository root.
