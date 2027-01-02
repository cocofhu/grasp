# Installation module

## Context

Shared platform services.

## Responsibilities

Installation stores the system name, description, unknown-model display name, brand text and pricing in the `settings` table. The [schema](schema) seeds the default name once. [Profile updates](installation.go) write only the specified fields in one transaction. TokenLedger supplies usage totals. Reporting owns price validation and cost calculations.

[Runtime settings](settings.go) show the startup configuration for this replica. Administrators can update the product name and home subtitle with `PUT /api/settings`. The HTTP decoder rejects runtime keys. The [sandbox reservation lock](api/capacity/lock.go) serializes new sandbox reservations across replicas.

The Gin router owns authorization and drain behavior. The OpenAPI file covers `GET /api/settings`, `PUT /api/settings` and `GET/PUT/PATCH /api/installation`. The profile-reader contract runs against the PostgreSQL implementation and the fixture in [installationtest](installationtest). Run the module tests with `./scripts/with-test-postgres.sh go test ./plugins/identity/installation/...`.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `Setting`
<!-- END GENERATED: owned tables -->

## Public API

The [API](api) defines profile, branding, pricing and read-only runtime settings.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `tokenledger`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Brand updates are atomic and never change the sandbox configuration.

## In-process state

Each service instance retains its startup configuration.

## Tests

Run `./scripts/with-test-postgres.sh go test ./plugins/identity/installation/...` from the repository root.
