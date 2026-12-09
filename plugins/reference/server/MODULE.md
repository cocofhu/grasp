# @ references

## Context

Solo and sessions. Application orchestration.

## Responsibilities

The reference module organizes suggestions for the conversation, workflow home, run dialogue, and public preview composers. It deduplicates and limits references when binding a message, then pins the referenced conversation message or artifact version when its turn starts.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

[`api`](../../../server/internal/reference/api/SEAM.md) defines sources, search parameters, request scope, and display results. [`module.go`](module.go) explicitly registers five sources and provides the service through the `Implementation` plugin slot. One GitHub search lane returns issues and pull requests. Discussions use their own lane. Callers validate scope and identity at the existing entry point, then pass scope IDs and repository snapshots to the reference module. [`http.go`](http.go) claims the seven `references/search` routes of the core with `plugin.Host.Handle`; the core registers them with their middleware and a handler that resolves the caller scope, and the plugin reads that scope with `plugin.ClaimFrom`. Without the plugin the routes are not registered.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `artifact`
- `solo`
<!-- END GENERATED: allowed dependencies -->

## Invariants

### Data and callers

- Solo stores the session and messages that contain references. Run stores the bindings for a workflow turn. Reading a bound reference starts by checking the receiving context, then calls the selected source. Artifact provides the original record, version, and file readers. Solo session references read `soloapi.References` for candidates, targets, and pinned anchors, and `soloapi.ReferenceHistory` for summaries and reads; see [`solo_actions.go`](solo_actions.go).
- GitHub issues, pull requests, and discussions use the same REST and GraphQL clients and credential selection, provided by the core `hostingapi.GitHubReferenceCapability` slot and implemented in [`github_actions.go`](github_actions.go). When reading a code-hosting reference, the plugin returns the existing instructions so the Agent reads the corresponding repository with its authorization.
- Search returns `conversationwire.SearchResult`. The specification and frontend types come from `server/openapi/paths/reference.yaml`. The picker renders labels from its frontend source registry.

## In-process state

Client caching and throttling follow SoloService. The existing composers manage search caching, cancellation, pagination, counts, and selection markers.

## Tests

Run `go test ./...` in `plugins/reference/server/` for plugin contracts and `go test ./internal/services ./internal/handlers ./internal/mcp/...` in the core `server/` for the existing entry points. Shared contracts cover source lifecycles and delegated parameters. HTTP characterizations and existing tests cover scope limits across entry points, GitHub queries, read pagination, bound artifact revisions, and bilingual messages. The frontend picker, clipboard, drag-and-drop, display, and browser tests use the same entry points.
