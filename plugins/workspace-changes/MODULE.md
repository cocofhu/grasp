# Workspace changes

## Context

Artifacts, previews, and tools.

## Responsibilities

Capture a baseline and Git comparisons for each task workspace. Chats sharing a checkout see the same comparison. A change can come from an Agent, another session or a manual edit, so snapshots carry no author or turn attribution.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `WorkspaceChangeBaseline`
- `WorkspaceChangeContent`
- `WorkspaceChangeGarbage`
- `WorkspaceChangeSnapshot`
<!-- END GENERATED: owned tables -->

This module owns `workspace_change_baselines`, `workspace_change_snapshots`, `workspace_change_contents`, and `workspace_change_garbages`. Table definitions live in `internal/store`. The module registers its tables through [schema.Tables](schema/schema.go).

## Public API

The [feature plugin](README.md) enables the reader and capture services. The [routes](routes/routes.go) receive the reader and the project through generated inputs. They bind the project’s session lookup and checkout resolver when the router is mounted. Each request checks the signed-in user’s ownership of the conversation before selecting its workspace. Each capture receives a [Git snapshot reader](../projects/workspaces/api/worktree/snapshots.go) bound to that directory. It can transfer Git objects and compare snapshots without managing a sandbox. Metadata reads and file content requests use the same workspace ID.

The [resident observer](module.go) requests one final comparison per authorized checkout before the sandbox creates its recovery point. The sandbox supplies a scoped directory opener. The [HTTP adapter](httpapi/changes.go) opens that directory only for a manual refresh. Listing snapshots can check availability without contacting the guest.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `projects`
<!-- END GENERATED: allowed dependencies -->

## Invariants

The composition root supplies a task workspace row lock. Baseline claims and comparison publication take this lock inside short transactions. Each publication retains the previous comparison for other open tabs and enqueues older archives for cleanup. A conversation ending or the sandbox sleeping leaves the workspace baseline intact.

Keep an unavailable entry for each initial member whose tree could not
be pinned. Its checkout commit may predate drafts in the initial workspace.
A repository added after the first capture uses the starting commit from
its checkout receipt. Persist each available starting tree and archive it.
When Git has pruned a start, mark that member unavailable and retry the
same commit on the next capture. Other members can still publish changes.
If exporting a pack fails, initialization, refresh and final capture retry
the recorded tree. They keep successful packs and the original baseline.
Capture clears manual Git index flags on a private copy. Paths outside a
sparse checkout may be absent without counting as deletions.

## In-process state

Captures share a concurrency budget and publish serially per owner. Module
`Start` collects archives immediately and then every minute. Module `Close`
cancels the cleanup loop and waits for it to exit. Refresh cancels with
its request. End-of-turn capture uses a separate lifetime bounded by a timeout.

## Tests

Run `./scripts/with-test-postgres.sh go test ./plugins/workspace-changes/...` from the repository root. PostgreSQL and the in-memory reader share a query contract. Tests cover archive retention, baseline recovery from a separate clone and access across conversations.
