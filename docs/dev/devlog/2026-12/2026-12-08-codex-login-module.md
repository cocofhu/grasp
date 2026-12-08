# Move Codex login renewal to its module

- Date: 2026-12-08
- Scope: `server/internal/codexlogin/`, Codex and Credential test fixtures in `server/internal/services/`, `server/cmd/server/main.go`, and the module manifest.
- Change: Move renewal state and its lifecycle into Codex login. Use the existing Credential compare-and-swap and Runtime delivery ports. Keep the startup and shutdown call sites and the existing Sandbox continuation test.
- Reason: Give the worker and token delivery rules a module owner ahead of retiring `services`.
- Verification: Run the Codex and Sandbox renewal contracts under the race detector, the complete server and architecture gates, and the preserved database modes and registration order. The constructor characterization covers hook binding, successful persistence before delivery, and token-free copies before the scheduled loop starts.
