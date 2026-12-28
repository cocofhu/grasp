# @ references

## Context

Conversation and sessions. Application orchestration.

## Responsibilities

Reference searches the selected sources for conversation composers and preview drawers. It deduplicates and limits selections when a message is prepared. Artifacts pin a version at preparation. Conversation references pin a snapshot when the turn starts. Each read resolves a saved handle in the live destination and dispatches to the selected source.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

[Registration](plugin.go) collects [source contributions](api/SEAM.md) in product order. [The module](module.go) supplies three [contracts](../conversation/records/api/chatref/reference_service.go).

- `Outputs.References` lets the turn loop prepare, pin and describe references.
- `Outputs.Search` serves the [three HTTP searches](routes/routes.go). [Search](search.go) asks the project for the user's session scope or snapshots the repositories selected for launch. Session candidates only match titles. Issues and pull requests share one lane. Discussions have a separate lane.
- `Outputs.Reader` serves [read_reference](tools/tools.go) and the optional download route. [Agent Loop](../agent-loop/plugin.go) supplies the lookup for user messages in the current context. Only a registered source can read the stored target and anchor. Only the [artifact source](parts/artifact/actions.go) supplies a file resolver.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `conversation`
<!-- END GENERATED: allowed dependencies -->

## Invariants

### Data and callers

- Conversation stores the session and messages that contain references. Reading a bound reference starts by checking the receiving context, then calls the selected source. Downloads and excerpts require current access to the artifact and use the same positive stored revision. Caller-supplied revisions cannot override it. Conversation references read `conversationapi.ReferenceIndex` for candidates, targets, and pinned anchors, and `conversationapi.ReferenceReader` for summaries and reads; see [`parts/conversation/actions.go`](parts/conversation/actions.go).
- GitHub issues, pull requests, and discussions share REST and GraphQL clients. [`parts/github/actions.go`](parts/github/actions.go) builds the `hostingapi.GitHubReferenceAccess` adapter from the project's opaque repository access during source installation. Each lookup checks the current repository binding. When reading a code-hosting reference, the plugin returns the existing instructions so the Agent reads the corresponding repository with its authorization.
- Search returns `chatref.SearchResult`. The specification and frontend types come from `plugins/reference/openapi/paths/reference.yaml`. The picker renders labels from its frontend source registry.

## In-process state

The conversation composers manage search caching, cancellation, pagination, counts, and selection markers.

## Tests

From the repository root run `go test ./plugins/reference/... ./internal/plugintest ./plugins/agent-loop/execution/... ./plugins/http/handlers ./plugins/mcp/host/...`. The [GitHub-only profile](../../cmd/gen-plugins/testdata/github-only-reference.yaml) runs the [source selection test](../../internal/plugintest/reference_selection_test.go) after pruning. Shared contracts cover source lifecycles and delegated parameters. HTTP characterizations and existing tests cover scope limits across entry points, GitHub queries, read pagination, bound artifact revisions, and bilingual messages. The frontend picker, clipboard, drag-and-drop, display, and browser tests use the same entry points.
