# Workspace changes

## Context

Artifacts, previews, and tools.

## Responsibilities

Workspace changes captures Git trees for Run and Solo and stores baselines, change snapshots, and individual file content. Lists read snapshot metadata. File endpoints read archives separately. HTTP routes use Run and Solo session authorization.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `WorkspaceChangeBaseline`
- `WorkspaceChangeContent`
- `WorkspaceChangeGarbage`
- `WorkspaceChangeSnapshot`
<!-- END GENERATED: owned tables -->

This module owns `workspace_change_baselines`, `workspace_change_snapshots`, `workspace_change_contents`, and `workspace_change_garbages`. Table definitions live in `internal/store`. The composition root calls `schema.Tables` in the original order.

## Public API

`httpapi` returns the [API DTOs](api/changes.go). Consumers use `Reader` for lists and files. The runtime uses `Module.Bind` to bind the current Sandbox as `Capture` for baselines, turn start and end, and refresh. API values carry owner, generation, workspace, node, iteration, and Git references. The implementation owns the Sandbox and archive streams.

The [`workspace-changes` feature plugin](../../../plugins/workspace-changes/README.md) provides the `Feature` slot. The composition root binds `Capture` and `Reader` only when that slot has a value. Without the plugin, turns record no snapshots and the change endpoints report the feature as unavailable. The owned tables, archive cleanup, and owner deletion stay active in every build.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
None.
<!-- END GENERATED: allowed dependencies -->

## Invariants

### Persistence and transactions

The composition root supplies the Run change-enabled read and the owner row locks for Run and Solo. Baseline setup reads the flag first, then locks the owner and reserves the baseline in the existing transaction. Baseline saves and snapshot publication lock the same owner in their respective existing transactions. Lists filter by generation. Files in a saved snapshot use owner and snapshot ID for authorization. Archive publication retains the last two queryable records. Archive deletion and garbage enqueue use one transaction.

The Lifecycle Run removal unit of work supplies its transaction in the context passed to `OwnerDeleter`. Solo supplies its already-bound transaction. Cleanup locks the owner, reads archive IDs, deletes file content, snapshots, and baselines, then queues archive cleanup.

## In-process state

Captures share a concurrency budget and publish serially per owner. Module
`Start` collects archives immediately and then every minute. Module `Stop`
cancels the cleanup loop at the existing drain boundary. Refresh cancels with
its request. End-of-turn capture uses a separate lifetime bounded by a timeout.

## Tests

Run `go test ./internal/workspacechanges/...` from `server/`. SQLite and the in-memory implementation run the same query contract. Module tests cover archive retention, baseline recovery from a separate clone, and rollback when Run or Solo deletion fails. The HTTP goldens live in `internal/handlers`.
