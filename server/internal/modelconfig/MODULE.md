# Modelconfig

## Context

Agents and models.

## Responsibilities

Modelconfig manages workspace model connections, model configurations, binding resolution, and upstream discovery. `modelrouting` holds shared data types for bindings, protocol validation, capabilities, and the catalog.

[`httpapi`](httpapi/routes.go) serves connection and configuration metadata, connection model discovery, and tool capabilities within the workspace session group. It uses the modelconfig API contracts for request and response data and shares the API error writers with the workspace routes.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `ModelConfiguration`
- `ModelConnection`
<!-- END GENERATED: owned tables -->

- `internal/store` owns `model_connections` and `model_configurations`. `schema` registers both tables in their original positions after credentials. The migration preserves query order, write order, and database error mapping.

## Public API

- `api` provides connection and configuration contracts and independently injectable binding and configuration readers. HTTP and Engine call those readers.
- `clicatalog.Backend` is the named enum shared by the CLI catalog, credentials, workflow execution records, and Solo execution records. Modelconfig routing DTOs use the same enum.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `credential`
<!-- END GENERATED: allowed dependencies -->

## Invariants

- `internal/app` preserves model-group validation, revisions, status transitions, auxiliary model checks, and upstream discovery. Reading a catalog does not write a connection. Binding resolution looks up the selected Credential and decrypts it after validation.
- Lifecycle orchestrates credential removal. When deleting a `model_api` credential, Modelconfig uses the unit of work's transaction context to remove connections with the original `credential_id` condition. Credential then deletes the credential.

## In-process state

The store uses the database handle supplied by the composition root. Connection and configuration lifecycle state is persisted in the database.

## Tests

Run `go test ./internal/modelconfig/... ./internal/modelrouting/...` from `server/`.
