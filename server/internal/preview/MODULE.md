# Preview

## Context

Artifacts, previews, and tools.

## Responsibilities

Preview owns app registrations, bindings and human reports. MCP and HTTP share the same registry. The Solo resident supplies the current binding for both workflow and standalone sessions. The HTTP layer checks the caller before serving the drawer.

The schema registry retains the historical Live table for database compatibility. No endpoint or execution path creates variant sessions.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `LiveSession`
- `PreviewIssue`
- `RunPreviewPort`
<!-- END GENERATED: owned tables -->

## Public API

The Preview contracts live in `api`. Callers use the registered preview and feedback services.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `agentcatalog`
- `run`
- `sandbox`
<!-- END GENERATED: allowed dependencies -->

## Invariants

The preview lifecycle retains the existing authorization scope and persisted identifiers.

The Lifecycle Run removal unit of work uses the [Run deletion contract](api/run_deletion.go) to remove feedback issues and registered ports in that order.

## In-process state

Bindings resolve against the current resident. Preview registrations and feedback survive process restarts.

## Tests

Run `go test ./internal/preview/...` from `server/`.
