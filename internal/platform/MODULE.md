# Platform infrastructure

## Context

Platform foundations.

## Responsibilities

Provide shared configuration, storage, schema, logging, and transport-neutral primitives used by server modules.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

The manifest lists the platform packages. [Worktree contracts](../worktree/worktree.go) describe checkout operations, and [snapshot contracts](../worktree/snapshots.go) describe Git captures. The shared models package provides value types. Each business module registers its own database tables.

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
