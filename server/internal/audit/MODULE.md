# Audit

Audit records append-only workspace events and supplies the filtered timeline, facets and export views. The public contracts in `api` use masked events, filters and aggregates. The module uses the incoming audit record's explicit time and attribution when provided and applies the existing fallback otherwise.

`internal/store` owns all SQL for `AuditEvent`. The table declaration and registration use the existing schema catalog, migrations and file-backed payload serializer. Records use one insert and log a database error before returning to the caller. Reads keep the existing query order, paging limits and dialect-specific matching. Audit acquires no application locks and starts no background workers.

The HTTP entry points retain workspace authorization and write an export event only after generating the attachment. During the composition migration, the legacy `services.NewAuditService` constructor and record types delegate here. Readers and recorders can depend on `api.Reader` and `api.Recorder` when composing directly.

`internal/app` applies attribution, masking and run or node association. `audittest` supplies the read and filter contract, exercised against the SQLite implementation. Run `go test ./internal/audit/...` from `server`. `TestM4AuditHTTPContract` in `internal/handlers` covers browser responses and export side effects against the captured Gin behavior.
