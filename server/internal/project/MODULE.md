# Project

## Context

Shared platform services.

## Responsibilities

Project manages Git repositories for Solo sessions and workflows, including clone addresses, credentials, and commit authors.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `Project`
<!-- END GENERATED: owned tables -->

- `internal/store` holds Project rows. `schema` supplies the Project row at its original registration position.

## Public API

- `api` provides repository values and catalog operations. Workflow validates bindings through the existence port. Engine freezes selected repositories through the read port. Solo uses the same catalog to read and write repositories and freeze its choices.
- `internal/app` normalizes inputs, sorts repositories, and freezes repository values. Git credential validation and Runtime share the Codehosting protocol, origin, and scope matching rules. Runtime and Sandbox query the current commit author and credential.
- Solo reads activity counts from tables owned by Solo. HTTP project details compute counts from the same frozen repository list.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
None.
<!-- END GENERATED: allowed dependencies -->

## Invariants

- The Lifecycle unit of work first has Workflow clean default bindings and then has Project delete the repository. Started Runs and Solo sessions keep their own repository snapshots from clone time.

## In-process state

Frozen repositories are persisted by their respective consumers. Project's own record is stored in the Project table.

## Tests

- Integration tests use `projecttest` to write fixed repository data.
- Run `go test ./internal/project/...` from `server/`.
