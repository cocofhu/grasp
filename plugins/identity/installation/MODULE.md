# Installation module

## Context

Shared platform services.

## Responsibilities

Installation owns the singleton profile and the `settings` table. Profile updates accept the installation name, description and unknown-model display name. The settings service resolves scheduling limits and brand overrides. Credential storage and masking belong to [Agent credentials](../../agent/credentials/MODULE.md).

- [API](api) defines the profile, scheduling values and HTTP payloads.
- [Installation](schema) creates the singleton profile when the database is first initialized.
- [Private store](internal/store) reads and writes Installation and Setting rows with the shared database handle.
- TokenLedger supplies usage totals. Reporting reads the price table through Installation and owns price validation and calculations.

Environment settings take precedence over stored settings. Invalid or missing stored values fall back to configuration. Updates validate the entire patch before writing all supplied, unlocked settings and brand values in one transaction. After a successful commit the settings service sends the complete [sandbox limits](api/settings.go) to the bound runtime. The runtime applies capacity, memory and timeout settings. The [schema](schema/tables.go) declares the profile and settings tables.

The Gin router owns authorization and drain behavior. The OpenAPI file covers `GET /api/settings`, `PUT /api/settings` and `GET/PUT/PATCH /api/installation`. The profile-reader contract runs against the SQLite implementation and the fixture in [installationtest](installationtest). Run the module tests with `go test ./plugins/identity/installation/...`.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `InstallationProfile`
- `Setting`
<!-- END GENERATED: owned tables -->

## Public API

The profile and scheduling contracts describe Installation values and patches.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `tokenledger`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Environment settings take precedence and runtime settings update after a successful commit.

## In-process state

The composition root supplies runtime setters to the Installation service.

## Tests

Run `go test ./plugins/identity/installation/...` from the repository root.
