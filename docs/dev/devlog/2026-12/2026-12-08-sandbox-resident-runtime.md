# 2026-12-08 Sandbox resident runtime ownership

- Date · 2026-12-08
- Scope · `server/internal/sandboxops/resident`, Sandbox and Solo operation ports, server and HTTP assembly, and resident test fixtures.
- The resident service owns the live connections, activity counters, locks, and remote lifecycle. Run and Solo consume the app operations, and Sandbox retains its persisted guest records, recovery points, and archives.
- The move preserves admission, archive and release ordering, native reattachment, and the existing wire formats and error mappings. The launch specification fixture moved byte for byte with its original test.
- Verification used the original test entry points, the full Sandbox, Solo, handler, and server entry point suites under the race detector, and the architecture, documentation, enum, and internationalization guards.
