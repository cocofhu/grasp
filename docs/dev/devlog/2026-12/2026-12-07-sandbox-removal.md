# Sandbox removal ownership

- **Date** 2026-12-07
- **Scope** `server/internal/{sandbox,sandboxops,services,handlers,router}`, `server/openapi.yaml`, Web API types
- **What** Move the existing resident removal sequence to Sandbox operations and document its DELETE contract.
- **Why** Keep the lock, persisted cleanup intent and record writes with Sandbox while the application coordinates Gateway and archive cleanup.
- **Verification** Final deletion error, continued cleanup state, Solo scope, successful HTTP deletion and subsequent 404/409, three database snapshots, Go and Web checks.
