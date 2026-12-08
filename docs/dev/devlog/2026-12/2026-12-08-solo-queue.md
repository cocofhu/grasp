# Solo queue and worker boundary

- **Date** 2026-12-08
- **Scope** `server/internal/{soloflow,services,handlers,router}`, `server/modules.json`, `server/openapi.yaml` and Web API types
- **What** Move the original Solo worker construction and queue edits into `soloflow`. Share typed responses and generated types for the browser and drawer queue contracts.
- **Why** The Solo record service checks ownership and supplies the existing chat. Solo flow owns the queue operations used by both entry points.
- **Verification** Compare the captured HTTP responses on the old and new paths. Exercise persistence, steering, cancellation and replay through the existing worker. Check the three database schema snapshots, the registered routes, API compatibility and generated types.
