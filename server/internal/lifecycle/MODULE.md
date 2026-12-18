# Lifecycle

## Context

Application orchestration.

## Responsibilities

Coordinate removals of projects and credentials that span module owners. Each owner validates references and participates in the caller’s transaction.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

ProjectRemoval.RemoveProject and CredentialRemoval.RemoveCredential implement the transaction boundary for their respective catalogs.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `credential`
- `modelconfig`
- `project`
- `workspacechanges`
<!-- END GENERATED: allowed dependencies -->

## Invariants

A failed operation must roll back all writes. Removing a catalog entry must not remove a workspace, branch or existing checkout.

## In-process state

The unit of work borrows the caller's database connection and passes the transaction through the request context.

## Tests

Run `go test ./internal/lifecycle/...` from `server/`. The work unit tests exercise ordering, rollback, and cross-domain effects.
