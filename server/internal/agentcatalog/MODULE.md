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

- [Catalog ports](api/catalog.go) separate Studio profile management, onboarding templates and runtime workspace access. Runtime defaults and files come from the same configured catalog. The [profile package](api/profile/profile.go) defines shared validation rules, import limits and MCP presets.
- Onboarding supplies localized Conversation content and the initial configuration. Agent catalog initializes or updates the built-in instructions under the existing write lock, preserving user files and settings. A language switch updates the built-in template only when its contents match the stored language.
- The composition root supplies model configuration resolution, binding validation, and product capability validation. Backend default directories and Runtime labels are generated from the same coding tool catalog. The `agentcapabilities` package validates the tools granted to each Agent.
- The Agent service serializes directory renames and updates the sidecar Git repository. It rejects attempts to delete or rename a protected built-in Agent.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `modelconfig`
<!-- END GENERATED: allowed dependencies -->

## Invariants

- ZIP exchange validates, plans, and writes in that order. Bulk workspace import creates a backup before overwriting and restores the original directory on failure. Studio validates a save before creating its sidecar baseline. Restoring an old commit uses the original workspace and metadata boundary.

## In-process state

- `internal/app` stores each Agent's `agent.json`, workspace directory, and sidecar Git repository. A lock on each Agent service serializes saving, deleting, renaming, ZIP operations, sidecar writes, and Conversation initialization. Shared configuration has its own directory and write lock. Reads keep their existing timing.

## Tests

Run `go test ./internal/agentcatalog/...` from `server/`.
