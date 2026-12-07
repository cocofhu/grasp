# Sandbox resume ownership

- **Date** 2026-12-07
- **Scope** `server/internal/{sandbox,sandboxops,services}`
- **What** Move the existing attach and resume sequence into Sandbox operations, including native snapshot resume and file recovery.
- **Why** Centralize Gateway calls while Sandbox holds the resident lock, checks durable release state, and preserves capacity admission and record ownership.
- **Verification** Interrupted-save attachment, missing-workload identity, saved checksum, snapshot and file recovery, final-write faults, shared capacity, architecture and three database snapshots.
