# Preview

## Context

Artifacts, previews, and tools.

## Responsibilities

Preview owns app registrations, feedback, and Live session storage. MCP owns
its transport and tools. Both MCP and HTTP use the same registrations and
binding lookups. Run supplies the workflow identity and the graph grant.
Sandbox supplies the current node or Solo binding and updates the Solo pin.
The server supplies the desktop callback to Preview and the language lookup
to the HTTP handlers.

`api.Access` supplies the preview binding and health operations used by HTTP.
`api.Feedback` serves human reports. `api.GateFeedback` supplies unresolved
reports to the gate flow in creation order. `api.Sessions` supplies Live state
on the existing database connection. Engine owns `liveMu`, admission and queue
ordering, event publication, and rollback after enqueue rejection. It releases
`liveMu` during the sandbox marker scan and checks the saved state and timestamp
again before settling the session.

GORM registers preview ports, feedback, and Live sessions at their original
positions 24, 25, and 38. The Live row stays in the private store. The existing
Run deletion transaction retains its references to the port and feedback tables
until #1474 moves its deletions to the owning transaction ports.

The router tests replay the original JSON responses and proxy methods. Engine
tests exercise Live queue rejection, concurrent reports, and gate snapshots.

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

Live preview and feedback state follow their existing module owners.

## Tests

Run `go test ./internal/preview/...` from `server/`.
