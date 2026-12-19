# Workspace module

## Context

Shared platform services.

## Responsibilities

Workspace owns the singleton profile and the `settings` table. It resolves the effective scheduling settings, brand overrides and the unknown-model display name. Workspace also owns the merge and masking rules for shared variables.

- [API](api) defines the profile, scheduling values and HTTP payloads.
- [Installation](schema) creates the singleton profile when the database is first initialized.
- [Private store](internal/store) reads and writes Workspace and Setting rows with the shared database handle.
- TokenLedger supplies usage totals. Reporting reads the price table through Workspace and owns price validation and calculations.

Environment settings take precedence over stored settings. Invalid or missing stored values fall back to configuration. Updates validate the entire patch before writing all supplied, unlocked settings and brand values in one transaction. Runtime setters run only after a successful commit and keep their existing order. The module adds no locks and retains the initialization-time runtime bindings. The shared schema registry keeps the same table registration order.

The Gin router owns authorization and drain behavior. The OpenAPI file covers `GET /api/settings`, `PUT /api/settings` and the existing `GET/PUT/PATCH /api/workspace`. The profile-reader contract runs against the SQLite implementation and the fixture in [workspacetest](workspacetest). Run the module tests with `go test ./internal/workspace/...`.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `Setting`
- `Workspace`
<!-- END GENERATED: owned tables -->

## Public API

The profile and scheduling contracts describe Workspace values and patches.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `tokenledger`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Environment settings take precedence and runtime settings update after a successful commit.

## In-process state

The composition root supplies runtime setters to the Workspace service.

## Tests

Run `go test ./internal/workspace/...` from `server/`.
