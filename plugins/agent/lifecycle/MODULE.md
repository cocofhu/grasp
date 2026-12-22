# Lifecycle

## Context

Application orchestration.

## Responsibilities

Coordinate removals of repositories and credentials that span module owners. Each owner validates references and participates in the caller’s transaction.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

RepositoryLifecycle.RemoveRepository and CredentialRemoval.RemoveCredential implement the transaction boundary for their respective catalogs. RepositoryLifecycle.PublishReferences locks the selected repository rows while Projects records a new checkout.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `credential`
- `modelconfig`
- `projects`
- `repositories`
<!-- END GENERATED: allowed dependencies -->

## Invariants

A failed operation must roll back all writes. A repository cannot be removed while a root or descendant workspace needs it, including an unfinished checkout. Only the requesting user's workspace names appear in the conflict response.

## In-process state

The unit of work borrows the caller's database connection and passes the transaction through the request context.

## Tests

Run `go test ./plugins/agent/lifecycle/... ./plugins/projects/lifecycle/...` from the repository root. The work unit tests exercise ordering, rollback, and cross-domain effects.
