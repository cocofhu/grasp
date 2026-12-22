# Repository

## Context

Shared platform services.

## Responsibilities

Repository manages Git repositories for project workspaces, including clone addresses, credentials, and commit authors.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `Repository`
<!-- END GENERATED: owned tables -->

- `internal/store` holds Repository rows. `schema` supplies the Repository row at its original registration position.

## Public API

- `api` provides repository values and catalog operations. The Projects module uses the catalog to freeze repository selections. Conversation reads and writes the same catalog.
- `internal/app` normalizes inputs, sorts repositories, and freezes repository values. Git credential validation and Runtime share the Codehosting protocol, origin, and scope matching rules. Runtime and Sandbox query the current commit author and credential.
- Conversation reads activity counts from tables owned by Conversation. HTTP repository details compute counts from the same frozen repository list.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
None.
<!-- END GENERATED: allowed dependencies -->

## Invariants

- The Lifecycle unit of work serializes new project references with repository deletion. Referenced repositories remain available for cold restores. Credentials are resolved again when needed, so a frozen selection cannot undo a revocation.

## In-process state

Frozen repositories are persisted by their respective consumers. Repository's own record is stored in the Repository table.

## Tests

- Integration tests use `repositorytest` to write fixed repository data.
- Run `go test ./plugins/projects/repositories/...` from the repository root.
