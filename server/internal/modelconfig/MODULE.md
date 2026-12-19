# Modelconfig

## Context

Agents and models.

## Responsibilities

Modelconfig manages installation model connections, model configurations, binding resolution, and upstream discovery.

[`httpapi`](httpapi/routes.go) serves connection and configuration metadata, connection model discovery, and tool capabilities within the authenticated route group. It uses the modelconfig API contracts for request and response data and shares the API error writers with the workspace routes.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `ModelConfiguration`
- `ModelConnection`
<!-- END GENERATED: owned tables -->

- `internal/store` owns `model_connections` and `model_configurations`. `schema` registers both tables in their original positions after credentials. Only the store records carry GORM tags. The application converts them to public values at the store boundary.

## Public API

- `api` provides connection and configuration contracts and independently injectable binding and configuration readers. HTTP handlers and session services use those readers.
- `api/modelrouting` owns model bindings, connection and configuration values, and the rules for selecting model groups and auxiliary models. It uses the platform enums `clicatalog.Backend` and `envauth.CredentialSecretKind`.
- `api/toolpolicy` checks bindings against coding tool capabilities and reports supported reasoning and service tiers. Its generated capability table comes from `go run ./cmd/gen-codingtools`. The web model picker and Go policy share `api/toolpolicy/provider_efforts.json`.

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

Run `go test ./internal/modelconfig/... ./cmd/gen-codingtools` and `go run ./cmd/gen-codingtools -check` from `server/`.
