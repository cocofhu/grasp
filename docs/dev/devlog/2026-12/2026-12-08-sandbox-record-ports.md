# Use Sandbox and Run record ports in preview

- Date: 2026-12-08
- Scope: `server/internal/sandbox/`, `server/internal/sandboxops/`, Run sandbox language, node lookup callers, and the architecture allowlist.
- Change: Store the supplied Sandbox database session in `database.Handle`. Route shared node lookups through the existing Sandbox record API and move the preview-language application entry into Sandboxops.
- Reason: Keep record access with the owning modules as the remaining resident lifecycle moves out of `services`.
- Verification: Reuse the original node, Solo, shared Run, and missing-scope fixtures. Check transaction rollback and statement cancellation on the original supplied database connection. The architecture check removes the resolved Sandbox storage field exception.
