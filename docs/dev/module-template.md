# MODULE.md template

Use the module name as the title and write the eight sections below in English.
Write Go comments in English. Follow the existing i18n rules for user-facing
text. Prefer relative links to files or package directories in the repository.

Place the file at `server/internal/<module>/MODULE.md`. A module registered at
`plugins/<module>/server` keeps its description in that package directory.
Refresh both marked sections from [the module manifest](../../server/modules/) `server/modules/<name>.json`
by running this command from `server/`.

```sh
go test ./internal/docguard -run '^TestModuleDocumentation$' -args -update-module-docs
```

## Context

Name the module's context from the manifest and describe its place in the system.

## Responsibilities

Summarize what the module does in one or two sentences.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

Add registration or storage notes after the generated block.

## Public API

Link to the service interfaces, DTOs, and supported entry points.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
None.
<!-- END GENERATED: allowed dependencies -->

Add dependency or transaction notes after the generated block.

## Invariants

Record ordering, persistence, lifecycle, and transaction guarantees.

## In-process state

Describe any process-local state, its owner, and its lifecycle.

## Tests

List the module's test command and the shared contracts it exercises.
