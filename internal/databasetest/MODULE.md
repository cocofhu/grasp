# Test support

## Context

Test-only support.

## Responsibilities

Provide database, authentication, transport, and module-specific fixtures for shared tests.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

Use the relevant test helper package listed in the module manifest.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
None.
<!-- END GENERATED: allowed dependencies -->

## Invariants

Shared fixtures exercise the same production contracts and schema where integration tests need them.

## In-process state

Each test owns and cleans up its fixtures.

## Tests

Run `go test ./internal/databasetest/... ./internal/authtest/...` from the repository root.
