# Platform infrastructure

## Context

Platform foundations.

## Responsibilities

Provide shared configuration, storage, schema, logging, and transport-neutral primitives used by server modules.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

The manifest lists the platform packages. Each package exposes the shared contract it owns.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
None.
<!-- END GENERATED: allowed dependencies -->

## Invariants

Core infrastructure supplies common storage and transport contracts. Domain modules own their table definitions.

## In-process state

Individual infrastructure packages document their own startup settings and shared state.

## Tests

Run `go test ./internal/database/... ./internal/filestore/... ./internal/config/...` from `server/`.
