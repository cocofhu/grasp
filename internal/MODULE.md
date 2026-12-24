# Build and repository checks

## Context

Engineering tools and test support.

## Responsibilities

Read product and plugin manifests for generators and check module boundaries, documentation, enum usage and localization. Test helpers live in dedicated test packages.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

Generators use [buildmanifest](buildmanifest). The server executable and plugin implementations cannot import this tree.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
None.
<!-- END GENERATED: allowed dependencies -->

## Invariants

The compiled server dependency graph contains no packages from this directory. Business fixtures belong to their owning plugins.

## In-process state

Checks operate on the current checkout or a temporary fixture. Nothing is initialized by the server.

## Tests

Run `go test ./internal/...` from the repository root.
