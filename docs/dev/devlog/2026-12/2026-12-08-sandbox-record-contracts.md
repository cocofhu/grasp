# 2026-12-08 Shared Sandbox record contracts

- Date 2026-12-08.
- Scope `server/internal/sandbox/sandboxtest`.
- Added a memory fake and one shared contract that also runs against the production SQLite store. It covers resident creation, lookup, update and removal, node selection and shared fallback, capacity and recovery transitions, and archive attribution and retention.
- The same cases pin the record behavior after the resident runtime moved. They exercise the existing store signatures and preserve the separate tests for transaction and connection behavior.
- Verified with `go test -race ./internal/sandbox/... -count=5` and the repository's server, documentation and root checks.
