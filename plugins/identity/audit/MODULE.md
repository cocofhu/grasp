# Audit

## Context

Shared platform services.

## Responsibilities

Audit records append-only installation events and supplies the filtered timeline, facets and export views. The public contracts in `api` use masked events, filters and aggregates. The module uses the incoming audit record's explicit time and attribution when provided and applies the existing fallback otherwise.

`internal/store` owns all SQL for `AuditEvent`. The schema catalog registers the table. A file-backed serializer stores the event payload. Records use one insert and log a database error before returning to the caller. Reads keep the existing query order, paging limits and dialect-specific matching. Audit acquires no application locks and starts no background workers.

[`httpapi`](httpapi/routes.go) serves the audit timeline, facets and export. The HTTP layer supplies account authorization, actor attribution, pagination and the API error writer. The export handler writes an audit event after generating the attachment. Other callers can depend on `api.Reader` and `api.Recorder` when composing directly.

`internal/app` applies attribution and masking. Session events use `sessionId` for both recording and filtering. `audittest` supplies the read and filter contract, exercised against the PostgreSQL implementation. Run `./scripts/with-test-postgres.sh go test ./plugins/identity/audit/...` from the repository root. `TestM4AuditHTTPContract` in `plugins/http/handlers` covers browser responses and export side effects against the captured Gin behavior.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `AuditEvent`
<!-- END GENERATED: owned tables -->

## Public API

Readers and writers use the masked timeline and event contracts in `api`.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
None.
<!-- END GENERATED: allowed dependencies -->

## Invariants

Recording uses a single insert. Export records its event after generating the attachment.

## In-process state

No application locks or independent background workers.

## Tests

Run `./scripts/with-test-postgres.sh go test ./plugins/identity/audit/...` from the repository root.
