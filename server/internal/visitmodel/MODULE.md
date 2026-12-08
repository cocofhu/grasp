# Visit model selection

## Context

Workflows and execution.

## Responsibilities

`Visits` validates a next-turn choice using the model configuration and the
Agent already resolved by the caller. The Run module owns reads and writes
through `VisitSelectionStore`. The transport adapter maps application visit
state to the existing browser and Embed model responses.

The original selection reads, validation and write remain in order. The
write records the choice for subsequent turns while the active turn uses its
existing routing. The application owns no store, lock or background worker.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

`Visits` uses the selected Agent and the visit selection port supplied by Run.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `agentcatalog`
- `modelconfig`
- `project`
- `run`
- `solo`
<!-- END GENERATED: allowed dependencies -->

## Invariants

The module reads the current visit, validates, then writes the next-turn selection in order.

## In-process state

No store, lock, or background worker.

## Tests

Run `go test ./internal/visitmodel/...` from `server/`.
