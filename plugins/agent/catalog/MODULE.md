# Agent catalog

## Context

Agents and models.

## Responsibilities

Agent catalog manages Agent definitions, MCP presets, ZIP exchange, and workspace Git history.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `CatalogHead`
<!-- END GENERATED: owned tables -->

## Public API

- [Catalog ports](api/catalog.go) separate Studio profile management, Assistant initialization and runtime workspace access. The runtime reads the selected profile directly. Studio lists complete profiles and reports an unavailable snapshot or unreadable files as HTTP 503. A healthy empty catalog returns an empty array, and a missing profile returns HTTP 404. The [profile package](api/profile/profile.go) defines shared validation rules, import limits and MCP presets.
- Onboarding supplies the English Assistant template and initial model binding. The catalog checks for an existing profile under the catalog lock. A retry preserves the saved profile and user files.
- The composition root supplies model configuration resolution, binding validation, and product capability validation. Backend default directories and Runtime labels are generated from the same coding tool catalog. The `grants` package validates the tools granted to each Agent.
- The Agent service serializes directory renames and updates the sidecar Git repository. The default Assistant follows the same rename and deletion rules as other profiles.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `modelconfig`
<!-- END GENERATED: allowed dependencies -->

## Invariants

- The profile owns its instructions, skill directories, MCP servers and environment. The skill menu and sandbox use the same profile files. ZIP export includes all files in each skill directory.

- ZIP exchange validates, plans, and writes in that order. Bulk workspace import creates a backup before overwriting and restores the original directory on failure. Studio validates a save before creating its sidecar baseline. Restoring an old commit uses the original workspace and metadata boundary.
- Studio returns a content revision for each Agent. A conditional PUT compares the revision inside the catalog edit and returns HTTP 409 for stale or deleted profiles. On success, the response carries the next revision from the same checkout. Clients that omit the revision retain the existing unconditional PUT contract.

- [Profile compatibility](internal/app/compatibility.go) runs on fresh single-profile reads and Studio listings. It can narrow saved grants to the installed tool set. Saving a profile still requires explicit valid grants, and ZIP export reads the original snapshot.

## In-process state

- `internal/store` obtains the current revision from SQL and checks out a verified S3 snapshot. `internal/app` edits a private copy with the Agent configuration, workspace and Git history. The revision advances only if its previous value still matches after upload. The process discards its temporary checkouts at shutdown.

- Single-profile reads may use a [Redis cache](internal/store/profile_cache.go) shared by the installation. The encrypted entry contains the profile before compatibility processing and expires after five minutes. Every hit must match the SQL snapshot reference so edits and revocations apply across nodes immediately. Cache failures fall back to the verified checkout.

## Tests

Run `go test ./plugins/agent/catalog/...` from the repository root.
