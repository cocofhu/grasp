# Separate the Artifact naming rules from MCP adapters

- Date: 2026-12-09
- Scope: `server/internal/artifact`, `server/internal/mcp`, module registry, command server composition and handler test wiring.
- What: Artifact owns filename and kind rules. MCP adapts the public Artifact service and delivery contracts at the existing composition points. The storage adapter keeps the original independent context, list allocation, revision and deletion behavior. The file adapter uses the existing attachment conversion supplied by the composition root.
- Why: Remove the final upward dependency from a domain module and leave its rules available to the application, fake storage and MCP. The naming rules use the existing Artifact API. MCP retains its structured protocol constants and checks them against the reserved kinds.
- Verification: SQLite MCP store listing characterization, Artifact and MCP tests, native delivery and rollback checks, three database schema snapshots and registration order, architecture and module documentation guards, and the repository checks. See [#1469](https://github.com/cocofhu/grasp/issues/1469) and [#1472](https://github.com/cocofhu/grasp/issues/1472).
