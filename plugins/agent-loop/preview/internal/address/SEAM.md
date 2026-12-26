# Preview addresses

## Capability

Preview owns the `preview-address` seam in [architecture.json](../../../../../architecture.json).
It binds a sandbox port to its session path and, when configured, an isolated
origin. The two addresses carry the same application path and raw query.

## Roles

| Role | Package or file | Responsibility |
| --- | --- | --- |
| Definition | [address](exposure.go) | Target, binding, provider interface, optional host matcher and registry |
| Provider | [pathproxy](../pathproxy/path.go) | Build a session proxy URL without issuing a ticket |
| Provider | [subdomain](../subdomain/subdomain.go) | Bind a random key and match the configured wildcard origin |
| Consumer | [Preview](../../addresses.go) | Register the app, project its addresses and check inbound requests |

[The registry](../../module.go) maps `none` to path-only access and `subdomain`
to isolated origins. [Runner settings](../../settings/resolve.go) resolve
`preview.expose.strategy` and per-Runner overrides. The default `auto` selects
a subdomain only with a configured base. [The policy](../../policy.go) shares
one provider per canonical origin. It remains fixed for the life of the node.

Binding uses the caller's context. Cancellation prevents issuing a new key.
A failed bind leaves the path available. A changed app entry on the same
sandbox and port retains its key. The current session's authorization and
stored binding determine whether MCP can return a standalone URL. Invalid
and retired ticket hosts stay outside platform routes. The proxy verifies
the owning Runner and current sandbox before forwarding the request.

## Contract tests

[RunContractTests](../addresstest/contract.go) checks identity, cancellation,
binding, encoded paths, raw queries and host matching. Each provider runs the
suite. [TestRegisteredPreviewProvidersRunContract](../../providers_test.go)
also checks the factories in the production registry.

## Add a provider

1. Implement `address.Exposer` in an internal provider package. Implement
   `address.Inbound` for a provider that claims preview hosts.
2. Register its key in [module.go](../../module.go) and list its package in
   the `preview-address` seam. Update Runner selection and validation.
3. Run the shared contract from the provider test and include the key in the
   registry test. Verify the HTTP round trip and update this table.
