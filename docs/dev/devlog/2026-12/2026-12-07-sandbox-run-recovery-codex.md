# Workflow sandbox recovery input and resident Codex ownership

- **Date** 2026-12-07
- **Scope** `server/internal/{run,sandbox,sandboxops,services}` and server composition
- **What** Give Run ownership of saved recovery reads and move the provider input, resident login files and login retries into Sandbox operations.
- **Why** Keep persisted Run queries with their owner and reduce Sandbox's dependency on Runtime while keeping its resident locks and state.
- **Verification** Frozen workflow input, visit ordering, default route, token-free copy and cancellation tests. Existing cold recovery and Codex renewal coverage, focused race, three database snapshots, and Server, Docs and root gates.
