# Project

## Context

Shared platform services.

## Responsibilities

Project manages Git repositories for folder workspaces, including clone addresses, credentials, and commit authors.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `Project`
<!-- END GENERATED: owned tables -->

- `internal/store` holds Project rows. `schema` supplies the Project row at its original registration position.

## Public API

- `api` provides repository values and catalog operations. Folders uses the catalog to freeze repository selections. Solo reads and writes the same catalog.
- `internal/app` normalizes inputs, sorts repositories, and freezes repository values. Git credential validation and Runtime share the Codehosting protocol, origin, and scope matching rules. Runtime and Sandbox query the current commit author and credential.
- Solo reads activity counts from tables owned by Solo. HTTP project details compute counts from the same frozen repository list.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
None.
<!-- END GENERATED: allowed dependencies -->

## Invariants

- The Lifecycle unit of work serializes new folder references with project deletion. Referenced projects remain available for cold restores. Credentials are resolved again when needed, so a frozen selection cannot undo a revocation.

## In-process state

Frozen repositories are persisted by their respective consumers. Project's own record is stored in the Project table.

## Tests

- Integration tests use `projecttest` to write fixed repository data.
- Run `go test ./internal/project/...` from `server/`.
