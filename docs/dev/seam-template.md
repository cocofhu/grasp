# SEAM.md template

Copy the sections below to `SEAM.md` in the definition package. Use the
capability name as the title. Write the seam description and Go comments in
English. Follow the repository's i18n rules for user-facing text. See the
[formatter example](../../server/internal/archguard/testdata/seam/internal/formatter/api/SEAM.md).

## Capability

State what callers can do and which behavior every implementation shares.
Name the owning module and the `server/architecture.json` entry under `seams`.

## Roles

| Role | Package or file | Responsibility |
| --- | --- | --- |
| Definition | Definition package directory | Interface, DTOs, error codes, named provider key, and registry |
| Provider | One package directory per provider | Registry key and implementation responsibility |
| Consumer | Each caller package | Which part of the capability it uses |

Capability methods take `context.Context` first and use transport-neutral
types. Each provider depends on the definition and platform packages.
Consumers call through the definition. Name the ordinary function in the
composition root or the owner's `module.go` that registers each provider.
List the names as they appear in code, along with the existing selection
configuration and defaults. Describe the explicit wiring for capabilities
without a provider selection setting.

## Contract tests

Link to the `<seam>test` package and list the behavior exercised by
`RunContractTests(t, newProvider)`. Record the success and error cases, plus
any cancellation or lifecycle behavior common to the implementations. Name the
test that checks that every registered key appears in the contract suite. These
cases describe guarantees the existing providers already meet.

## Add a provider

1. Implement the interface in its own provider package. Reuse the current
   configuration and defaults when the capability already has a selector.
2. Register the provider explicitly from the composition root or owning
   module's `module.go` with the definition's `Registry.Register` method.
   Add the provider package to the seam's `providers` in
   `server/architecture.json`, keeping `definition` and `providers` directories
   relative to `server/` and `config` aligned with the existing selection key.
3. Run the shared contract from the provider's test and include its registered
   key in the coverage test. Use the same cases for all providers.
4. Update the provider table above. Verify the shared contract, registration
   coverage, and archguard before opening the PR.
