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

The [schema registry](../../cmd/grasp/serverschema/schema.go) collects the tables declared by each owning module. At every startup, Storage takes the database lock, runs `AutoMigrate` on the selected models and seeds the initial data. Seeds preserve existing records. Deployment settings take effect when the process starts.

## In-process state

The composition root initializes services and shutdown coordination for the server process.

## Tests

Run `go test ./cmd/... ./cmd/grasp/serverschema/...` from the repository root.
