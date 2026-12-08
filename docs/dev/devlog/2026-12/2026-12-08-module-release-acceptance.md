# 2026-12-08 Module release acceptance

- Date: 2026-12-08
- Scope: `scripts/release-acceptance.py`, `scripts/release-acceptance/`, and `docs/dev/modules-release-review.md`.
- Change: Added a standalone acceptance runner for the exact `main` and `release/modules` sources, read evidence for existing SQLite, MySQL 8.4 and PostgreSQL 16 installations, independent same-host performance samples, and instructions for the full CI suites and the real-database browser probes.
- Reason: The release review requires a direct upgrade and representative persisted data before the aggregate PR. The default MySQL strict-mode Run creation failure #1589 must remain visible in the report.
- Verification: On the `be69792e` and `3e34e913` source pair, checked original-database startup and all eight recorded reads on the three dialects, with five measured starts and 30 requests per endpoint per start. Real Chromium and WebKit exercised the persisted Run and public share on both versions and all three dialects. SQLite and PostgreSQL created a Run through both original HTTP entry points. MySQL preserved the same 1292 error on both, and the historical Run seeded through `main`'s persistence code could be read. Root, docs and documentation-language gates passed. The guide records the complete browser suite and the native Agent and restart procedures for the Docker runner.
