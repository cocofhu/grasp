# Agent catalog

## Context

Agents and models.

## Responsibilities

Agent catalog manages Agent definitions, shared configuration, role templates, MCP presets, ZIP exchange, and workspace Git history.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

- `api` defines Agent data and the configuration, workspace, and shared settings interfaces. Studio HTTP uses those three interfaces. Engine, Workflow, Solo, and Preview use the same Agent value, and each caller chooses when to read the effective configuration.
- Onboarding supplies localized Solo content and the initial configuration. Agent catalog initializes or updates the built-in instructions under the existing write lock, keeping saved custom files and legacy configuration fields.
- The composition root supplies model configuration resolution, binding validation, and product capability validation. Backend default directories and Runtime labels are generated from the same coding tool catalog. Agents and execution graphs share the capability types in `agentcapabilities`.
- The HTTP entry point renames the Agent directory, then uses Workflow's existing transaction to update references. A transaction failure follows the existing reverse rename procedure.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `modelconfig`
<!-- END GENERATED: allowed dependencies -->

## Invariants

- ZIP exchange validates, plans, and writes in that order. Bulk workspace import creates a backup before overwriting and restores the original directory on failure. Studio validates a save before creating its sidecar baseline. Restoring an old commit uses the original workspace and metadata boundary.

## In-process state

- `internal/app` stores each Agent's `agent.json`, workspace directory, and sidecar Git repository. A lock on each Agent service serializes saving, deleting, renaming, ZIP operations, sidecar writes, and Solo initialization. Shared configuration has its own directory and write lock. Reads keep their existing timing.

## Tests

Run `go test ./internal/agentcatalog/...` from `server/`.
