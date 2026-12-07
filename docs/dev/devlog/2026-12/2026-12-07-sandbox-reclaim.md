# Sandbox save and release ownership

- **Date** 2026-12-07
- **Scope** `server/internal/{sandbox,sandboxops,services,handlers,router}`, `server/openapi.yaml`, Web API types
- **What** Move the save and release sequence into Sandbox operations. Document the Stop and Cleanup response shapes and generate their client types.
- **Why** Keep Sandbox eligibility, durable intent and record writes with the resident owner. Let the application sequence activity probes, workspace backup and Gateway Stop under the existing resident lock.
- **Verification** Stop and Cleanup HTTP snapshots, release with a missing backup, existing idle activity, retention, recovery and capacity tests, three database snapshots, Go and Web checks.
