# Sandbox resident launch and transport

- **Date** 2026-12-07
- **Scope** `server/internal/{envauth,runtime,sandboxgw,sandboxops,services}` and server composition
- **What** Move launch preparation, binding fingerprints, readiness and reconnect into Sandbox operations. Keep project authorization as a value input to the original clone loop.
- **Why** Remove the Sandbox record owner's dependency on Runtime and let Solo read applied settings through its existing resident lock.
- **Verification** Three original launch snapshots, persisted state and ACP readiness, repository credential and MCP contracts, recovery and model-switch tests, race, three database snapshots and directory gates.
