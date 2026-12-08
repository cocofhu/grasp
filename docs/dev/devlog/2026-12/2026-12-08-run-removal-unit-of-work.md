# 2026-12-08 Run removal unit of work

- Date 2026-12-08.
- Scope covers Lifecycle, Run, Artifact, Preview, Sandbox, WorkspaceChanges, and module assembly.
- Lifecycle now calls each owner's deletion port in the original transaction. Run keeps its outer pre-read, error mapping, second status check, workspace owner lock, and final delete. Workspace archive cleanup still queues retirement before the transaction commits.
- This gives each module ownership of its writes and registers the cross-module operation for the transaction guard under #1474 item 1.
- On SQLite, MySQL 8.4, and PostgreSQL 16, 117 recorded statements matched the old implementation after normalizing generated archive queue timestamps. Refusing the final Run delete restored the dependent rows and rolled back archive retirement. The re-read rejected a Run that disappeared or moved to an active status after the pre-read.
