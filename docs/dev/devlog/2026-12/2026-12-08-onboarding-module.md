# 2026-12-08 Onboarding and Agent team provisioning

- Date 2026-12-08
- Scope `server/internal/onboarding`, `server/internal/{services,handlers}`, `server/cmd/server`, `server/openapi.yaml` and the generated Web declarations.
- Onboarding and Team now own their existing provisioning logic. The composition root supplies the same model, workflow, workspace and project operations. Team progress and retries use their original state and lock.
- The four existing endpoints use the module request and response contracts. OpenAPI records the original authentication, errors, state transitions and JSON shapes.
- The 20 original HTTP responses, baseline workflow and rollback suites, database schema snapshots and table registration order provide the comparison.
