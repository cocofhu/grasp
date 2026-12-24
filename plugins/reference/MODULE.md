# @ references

## Context

Conversation and sessions. Application orchestration.

## Responsibilities

The reference module organizes suggestions for session composers, new conversations and preview drawers. It deduplicates and limits references when binding a message, then pins the referenced conversation message or artifact version when its turn starts.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

[`api`](api/SEAM.md) defines sources, search parameters, request scope, and display results. [`plugin.go`](plugin.go) takes ordered source contributions and returns `Outputs.References`. [`module.go`](module.go) registers those contributions. Conversation consumers access the resulting service through [chatref.ReferenceService](../conversation/records/api/chatref/reference_service.go). One GitHub search lane returns issues and pull requests. Discussions use their own lane. Callers validate scope and identity at the existing entry point, then pass scope IDs and repository snapshots to the reference module. [`routes/routes.go`](routes/routes.go) mounts the three authenticated search endpoints through the generated HTTP registry. The project reader checks session membership. For a new launch, [search](search.go) builds the selection and asks the project repository catalog for a snapshot before invoking any source.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `conversation`
<!-- END GENERATED: allowed dependencies -->

## Invariants

### Data and callers

- Conversation stores the session and messages that contain references. Reading a bound reference starts by checking the receiving context, then calls the selected source. Artifact provides the original record, version, and file readers. Conversation references read `conversationapi.ReferenceIndex` for candidates, targets, and pinned anchors, and `conversationapi.ReferenceReader` for summaries and reads; see [`parts/conversation/actions.go`](parts/conversation/actions.go).
- GitHub issues, pull requests, and discussions share REST and GraphQL clients. [`parts/github/actions.go`](parts/github/actions.go) builds the `hostingapi.GitHubReferenceAccess` adapter from the project's opaque repository access during source installation. Each lookup checks the current repository binding. When reading a code-hosting reference, the plugin returns the existing instructions so the Agent reads the corresponding repository with its authorization.
- Search returns `chatref.SearchResult`. The specification and frontend types come from `plugins/reference/openapi/paths/reference.yaml`. The picker renders labels from its frontend source registry.

## In-process state

The conversation composers manage search caching, cancellation, pagination, counts, and selection markers.

## Tests

Run `go test ./...` in `plugins/reference/` for plugin contracts and `go test ./plugins/agent-loop/execution/... ./plugins/http/handlers ./plugins/mcp/host/...` in the core `server/` for the HTTP and tool entry points. Shared contracts cover source lifecycles and delegated parameters. HTTP characterizations and existing tests cover scope limits across entry points, GitHub queries, read pagination, bound artifact revisions, and bilingual messages. The frontend picker, clipboard, drag-and-drop, display, and browser tests use the same entry points.
