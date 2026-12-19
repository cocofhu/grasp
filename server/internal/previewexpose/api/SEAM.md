# Preview exposure

## Capability

Select the browser exposure for a registered preview, bind it to the
configured provider, compute its URL, and recognize inbound preview hosts.
The `platform` module owns the `previewexpose` seam in `server/architecture.json`.

## Roles

| Role | Package | Responsibility |
| --- | --- | --- |
| Definition | [`previewexpose/api`](exposure.go) | Target, binding, selector, exposure interfaces and registry |
| Provider | [`provider/direct`](../provider/direct/direct.go) | Use the registered upstream address as the browser URL |
| Provider | [`provider/subdomain`](../provider/subdomain/subdomain.go) | Bind a random key and match incoming requests to the configured origin |
| Provider | [`provider/none`](../provider/none/none.go) | Leave standalone browser exposure disabled |
| Consumer | `mcp` | Bind and present preview registrations |
| Consumer | `handlers` | Match preview Hosts and verify the registration's owning inbound |

[`module.go`](../module.go) explicitly registers `direct`, `subdomain`, and
`none`. The policy uses the existing `preview.expose.strategy` setting and
connection overrides. Auto selection continues to use the gateway transport,
private endpoints and configured origin. Connections with the same canonical
origin share one inbound provider instance. The composition root supplies the
same policy to MCP and HTTP.

Binding uses the caller's context. Subdomain binding checks cancellation
before drawing a key. URL construction and Host matching are pure. A claimed
host remains in the preview trust boundary even with an invalid or retired
key. The MCP projection exposes a browser URL only when the current session is
authorized and the stored strategy matches the selected provider. A registration
without a strategy must be bound before it can expose a URL.

## Contract tests

[`previewexposetest.RunContractTests`](../previewexposetest/contract.go) covers
provider identity, binding, key format, URL, cancellation, and optional Host
matching. Each provider calls the shared suite. `TestRegisteredPreviewProvidersRunContract`
runs the suite for the three factories from the production registry. The
policy tests verify that canonical-equivalent origins share an instance.

## Add a provider

1. Implement `api.Exposer` in a provider package. Add `api.Inbound` for an
   implementation that claims preview Hosts.
2. Add a typed key, explicitly register the factory in `module.go`, and
   declare the directory in the manifest's `previewexpose` seam.
3. Keep the policy selection and configuration explicit. Run the shared
   contract from the provider package and include its key in the registry test.
4. Update this table and run the preview integration tests and archguard.
