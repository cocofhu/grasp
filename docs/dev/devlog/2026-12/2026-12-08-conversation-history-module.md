# Move conversation and reference history to its module

- Date: 2026-12-08
- Scope: `server/internal/history/`, Reference presentation, Run reference lookup, MCP composition, Solo context and its tests.
- Change: Move history and attached-reference reads to History. Keep Solo context assembly on the same history renderer. Place the existing Run existence query next to the frozen references it protects.
- Reason: Assign the pagination, cursor and reference read rules to the module that owns their contract as `services` is retired.
- Verification: Replay the original history, reference authorization, context attachment and bilingual golden tests. The added context test verifies the original stored messages and cursor scope. The architecture guard confirms the direct History-to-Run table exception can be removed.
