# Sandbox node and desktop observation

- **Date** 2026-12-07
- **Scope** `server/internal/{sandbox,sandboxops,services,handlers,router}`, `server/modules.json`, `server/openapi.yaml`, Web API types
- **What** Use Sandbox operations to observe run node sandboxes, read their logs and reach the existing ACP desktop connection. Publish the four existing HTTP contracts and generate their types.
- **Why** Keep node and shared archive lookup in the Sandbox record owner while the application reads live processes and reuses the same desktop session.
- **Verification** Fourteen existing response cases, desktop authorization and clipboard tests, route inventory, strict OpenAPI diff, database snapshots, Go and Web checks.
