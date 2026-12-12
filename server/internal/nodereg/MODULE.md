# Node registry

## Context

Workflows and execution.

## Responsibilities

Register built-in workflow node types and their capability contracts.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

The [node type seam](api/SEAM.md) describes node metadata, providers, and registration.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `mcp`
<!-- END GENERATED: allowed dependencies -->

## Invariants

The registry exposes only input, Agent and output. An Agent visit delegates to the workflow session port.

## In-process state

The composition assembles the registry in the original order.

## Tests

Run `go test ./internal/nodereg/...` from `server/`.
