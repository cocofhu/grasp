# Platform infrastructure

## Context

Platform foundations.

## Responsibilities

Load process configuration from plugin settings, log events, coordinate shutdown, and render plugin-owned messages. Generated code assembles the selected database schemas and the API error vocabulary. Plugins own their storage, models and business logic.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

The manifest lists the platform packages. Plugins publish their own data contracts and register their own tables. Projects defines the [worktree operations](../plugins/projects/workspaces/api/worktree/worktree.go) and [snapshot contracts](../plugins/projects/workspaces/api/worktree/snapshots.go). Conversation defines the [attachment contract](../plugins/conversation/records/api/attachments/service.go) and [history messages](../plugins/conversation/records/api/message/history.go).

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
None.
<!-- END GENERATED: allowed dependencies -->

## Invariants

Core infrastructure supplies common storage and transport contracts. Domain modules own their table definitions.

The database package creates missing tables only while installing an empty
store or resuming a matching, unfinished bootstrap. Reopening an installation
and issuing setup codes both validate the live catalog against the embedded
dialect snapshot. Neither operation repairs or migrates the schema.

## In-process state

Individual infrastructure packages document their own startup settings and shared state.

## Tests

Run `go test ./plugins/storage/database/... ./plugins/storage/filestore/... ./internal/config/...` from the repository root.
