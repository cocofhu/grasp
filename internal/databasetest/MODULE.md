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

Each test owns and cleans up its fixtures. PostgreSQL fixtures set the
connection search path to a unique schema. Reuse the same config and payload
directory for controllers or subprocesses sharing an installation. If a
subprocess must exit abruptly, allocate its schema in the parent.

## Tests

Run `./scripts/with-test-postgres.sh go test ./internal/databasetest/...`
from the repository root. The wrapper uses a dedicated `TEST_POSTGRES_DSN`
or starts a disposable PostgreSQL 16 service in Docker. MySQL integration
cases also need `TEST_MYSQL_DSN`.
