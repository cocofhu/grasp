# 2026-12-09 External database key for release acceptance

- Date 2026-12-09
- Paths `scripts/release-acceptance/agent-server.py` and `docs/dev/modules-release-review.md`
- The fixture launcher supplies a per-run key from its private configuration to the external database server and its setup-code invocation. The guide creates that configuration with mode 0600.
- The first PostgreSQL acceptance job reached the credential endpoint and received HTTP 412 because the automatic key file is available with SQLite. The Agent harness deliberately limits the inherited environment.
- The launcher was exercised with all three dialect settings and both invocations. This change is confined to release acceptance.
