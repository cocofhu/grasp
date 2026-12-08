# 2026-12-08 Transaction boundaries in archguard

- Date — 2026-12-08.
- Scope — `server/internal/archguard`, module database handles, `AGENTS.md`, and the module guide.
- Change — Detect participants in GORM transaction closures and require a registered app-layer unit of work when more than one module participates. Detect `*gorm.DB` fields in module internal structs and replace existing fields in the audited modules with `database.Handle`.
- Reason — Keep cross-module operations on the original transaction while the remaining cascades move to a registered unit of work under #1474.
- Verification — Run positive and negative guard fixtures, the affected modules' existing tests, and the SQLite, MySQL, and PostgreSQL savepoint and schema checks. Compare the original registration order and guard categories.
