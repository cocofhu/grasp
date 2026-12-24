## Summary

-

## Why

-

## Test plan

- [ ] Relevant unit/integration tests pass
- [ ] Configuration doc is current (`go run ./cmd/gen-configdoc -out docs/reference/CONFIGURATION.md -check`)
- [ ] README / GATEWAY / server docs updated when public behavior changes
- [ ] No credentials or organization-private URLs were added
- [ ] Module: this change belongs to `<module>` in the owning `architecture.json` (or N/A)
- [ ] Refactor without behavior change: JSON snapshots, schema snapshot and test assertions are unchanged
- [ ] Changed a module manifest, `architecture.json`, an allowlist or guard code? Give the reason and the issue that removes the entry
- [ ] New or changed routes and module APIs are reflected in `plugins/<name>/openapi/paths/<module>.yaml` and the module `api` package

## Compatibility and risk

Describe breaking changes, migrations, release-contract changes, or state none.
