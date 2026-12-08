# Lifecycle

## Context

Workflows and execution. Application orchestration.

## Responsibilities

Lifecycle coordinates deletions and cleanup across domains. The manifest registers its units of work in `server/modules.json`.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

- `CredentialRemoval.RemoveCredential` first has Credential read and validate the credential. For a `model_api` credential, Modelconfig removes its model connections before Credential deletes the credential.
- `ProjectRemoval.RemoveProject` first has Workflow remove the repository from its defaults, then has Project delete the repository.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `credential`
- `modelconfig`
- `project`
- `workflow`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Each unit of work gives both participating owners the same database transaction from its context. Credential callers run the Codex cleanup after commit.

## In-process state

The unit of work borrows the caller's database connection and passes the transaction through the request context.

## Tests

Run `go test ./internal/lifecycle/...` from `server/`. The work unit tests exercise ordering, rollback, and cross-domain effects.
