# Workspace module

Workspace owns the singleton profile and the `settings` table. It resolves the effective scheduling settings, brand overrides and the unknown-model display name. Workspace also owns the variable merge and masking rules used by Workflow.

- [API](api) defines the profile, scheduling values and HTTP payloads.
- [Private store](internal/store) reads and writes Workspace and Setting rows with the shared database handle.
- Workflow supplies its own count and default variables. TokenLedger supplies usage totals. Reporting reads the price table value through Workspace and continues to own price validation and calculations.

Environment settings take precedence over stored settings. Invalid or missing stored values fall back to configuration. Updates validate the entire patch before writing all supplied, unlocked settings and brand values in one transaction. Runtime setters run only after a successful commit and keep their existing order. The module adds no locks and retains the initialization-time runtime bindings. The shared schema registry keeps the same table registration order.

The Gin router owns authorization and drain behavior. The OpenAPI file covers `GET /api/settings`, `PUT /api/settings` and the existing `GET/PUT/PATCH /api/workspace`. The profile-reader contract runs against the SQLite implementation and the fixture in [workspacetest](workspacetest). Run the module tests with `go test ./internal/workspace/...`.
