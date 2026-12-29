# Agent catalog

## Context

Agents and models.

## Responsibilities

Agent catalog manages Agent definitions, shared configuration, MCP presets, ZIP exchange, and workspace Git history.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `CatalogHead`
<!-- END GENERATED: owned tables -->

## Public API

- [Catalog ports](api/catalog.go) separate Studio profile management, Assistant initialization and runtime workspace access. Runtime defaults and files come from the same configured catalog. Studio lists complete profiles and reports an unavailable snapshot or unreadable files as HTTP 503. A healthy empty catalog returns an empty array, and a missing profile returns HTTP 404. The [profile package](api/profile/profile.go) defines shared validation rules, import limits and MCP presets.
- Onboarding supplies the English Assistant template and initial model binding. The catalog checks for an existing profile under the catalog lock. A retry preserves the saved profile and user files.
- The composition root supplies model configuration resolution, binding validation, and product capability validation. Backend default directories and Runtime labels are generated from the same coding tool catalog. The `grants` package validates the tools granted to each Agent.
- The Agent service serializes directory renames and updates the sidecar Git repository. The default Assistant follows the same rename and deletion rules as other profiles.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `modelconfig`
<!-- END GENERATED: allowed dependencies -->

## Invariants

- ZIP exchange validates, plans, and writes in that order. Bulk workspace import creates a backup before overwriting and restores the original directory on failure. Studio validates a save before creating its sidecar baseline. Restoring an old commit uses the original workspace and metadata boundary.

## In-process state

- `internal/store` obtains the current revision from SQL and checks out a verified S3 snapshot. `internal/app` edits a private copy with the Agent configuration, workspace and Git history. The revision advances only if its previous value still matches after upload. Shared configuration has a separate revision. The process discards its temporary checkouts at shutdown.

## Tests

Run `go test ./plugins/agent/catalog/...` from the repository root.
