# 2026-12-08 Shared Notification and Solo record contracts

Added test packages under `server/internal/notification` and `server/internal/solo`.
Both suites exercise the existing SQLite implementation and a reusable memory fake.

The Notification contract covers first access, read-marker isolation and idempotence,
filters, and pagination. The Solo contract covers session writes, owner-scoped reads,
active ordering, and transcript cursors. These cases give callers a tested substitute
for the stored records.

The test packages are registered in `server/modules.json`. Run the shared cases
with `go test -race ./internal/notification/... ./internal/solo/...` from `server/`.
