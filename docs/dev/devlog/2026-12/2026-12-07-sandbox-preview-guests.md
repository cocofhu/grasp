# Isolated preview guests and Solo MCP scope

- **Date** 2026-12-07
- **Scope** `server/internal/{sandbox,sandboxops,services,handlers}`, server composition
- **What** Move isolated preview chat, skill, model lookup and attachment handling to Sandbox operations. Bind the existing Host through a Solo scope interface.
- **Why** Keep Sandbox records and the resident lock with their current owner while preview chat and MCP scope effects use focused application interfaces.
- **Verification** Preview guest bridge and usage tests, WebSocket stream and cancellation, Solo namespace lifetime and pending ask isolation, HTTP contract fixtures, schema snapshots on SQLite, MySQL and PostgreSQL, Server gates and focused race tests.
