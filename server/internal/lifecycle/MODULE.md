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

ProjectLifecycle.RemoveProject and CredentialRemoval.RemoveCredential implement the transaction boundary for their respective catalogs. ProjectLifecycle.PublishReferences locks the selected repository rows while Folders records a new checkout.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `credential`
- `folders`
- `modelconfig`
- `project`
- `workspacechanges`
<!-- END GENERATED: allowed dependencies -->

## Invariants

A failed operation must roll back all writes. A project cannot be removed while a root or descendant workspace needs it, including an unfinished checkout. Only the requesting user's workspace names appear in the conflict response.

## In-process state

The unit of work borrows the caller's database connection and passes the transaction through the request context.

## Tests

Run `go test ./internal/lifecycle/...` from `server/`. The work unit tests exercise ordering, rollback, and cross-domain effects.
