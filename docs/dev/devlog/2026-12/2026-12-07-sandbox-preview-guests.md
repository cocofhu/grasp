# Isolated preview guest ownership

- **Date** 2026-12-07
- **Scope** `server/internal/{sandbox,sandboxops,services,handlers}`, server composition
- **What** Move isolated preview chat, skill, model lookup and attachment handling to Sandbox operations.
- **Why** Let Sandbox retain its existing records and resident lock while the preview WebSocket uses a focused chat interface.
- **Verification** Preview guest bridge and usage tests, WebSocket stream and cancellation, HTTP contract fixtures, schema snapshots on SQLite, MySQL and PostgreSQL, Server gates and focused race tests.
