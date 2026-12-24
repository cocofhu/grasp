# Formatter seam example

The `formatter` seam formats text with a provider selected by the composition root. This example lives in archguard testdata and uses explicit assembly.

| Role | Package | Responsibility |
| --- | --- | --- |
| Definition | `internal/formatter/api` | Declares the context-first `Provider.Format` interface, typed `Name` and registry. |
| Provider | `internal/formatter/uppercase` | Implements the interface using the definition and a platform text helper. |
| Consumer | `internal/consumer` | Receives a `Provider` from the composition root and calls its interface. |

`internal/formatter/module.go` explicitly registers the concrete provider. `cmd/example` selects the existing typed name once and passes the provider to the consumer. The empty `config` field records the example’s explicit selection.

The contract in `internal/formatter/formattest` checks empty input, nonempty output for nonempty input and repeatable results. The provider test runs this suite and verifies its uppercase behavior. The example's composition test runs the same suite for every registered name and checks that each factory ran.

## Add a provider

1. Add a package that implements `api.Provider` and a typed name in the definition.
2. Register the implementation in the composition root or in the owning module's `module.go`. Update its package ownership and provider entry in the fixture manifest.
3. Call `formattest.RunContractTests` from the new provider's test, then run `go test ./...` from the fixture root.
