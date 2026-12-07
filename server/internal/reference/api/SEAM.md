# Reference sources

## Capability

Search, resolve, describe, pin and read a reference within its authorized
conversation or workflow scope. The `reference` module owns the
`reference-sources` seam in `server/modules.json`.

## Roles

| Role | Package | Responsibility |
| --- | --- | --- |
| Definition | [`reference/api`](source.go) | Source operations, caller scope, registry, and display metadata |
| Provider | [`source/solo`](../source/solo/source.go) | Sessions, snapshot anchors, and history |
| Provider | [`source/githubissue`](../source/githubissue/source.go) | Issues and the shared GitHub lane |
| Provider | [`source/githubpr`](../source/githubpr/source.go) | Pull requests and the shared GitHub lane |
| Provider | [`source/githubdiscussion`](../source/githubdiscussion/source.go) | Discussions and their own query lane |
| Provider | [`source/artifact`](../source/artifact/source.go) | Artifact search, version pins, and file reads |
| Consumer | [`reference`](../module.go) | Select the source, deduplicate, and assign local handles |
| Consumer | `services` and `handlers` | Validate caller scope and use the registered operations on the existing entrances |
| Consumer | `mcp` | Authorize the current endpoint and pass the attached reference to the conversation reader |

The module registers all five sources explicitly. Issue and PR use the same
search implementation, counts and case-folded target key. Discussion has a
separate search lane and key. Data operations use the existing Solo, Run,
Artifact and GitHub adapters. File attachments and the history response use
the existing wire values.

## Contract tests

Each provider runs `referencetest.RunContractTests` for candidate shape,
invalid input errors, read authorization, cursor and context forwarding, and
both language declarations. `TestRegisteredSourcesRunContract` checks the
same contract from the production registry. HTTP and MCP integration tests
cover the repository scope and credential selection, attached versions,
legacy references, and Solo history authorization.

## Add a provider

1. Create a source package and declare its target handling, search lane,
   display policy, and data operation bindings.
2. Register its named kind in `reference/module.go` and list the provider in
   `server/modules.json`. Run the shared contract from the source package and
   include its kind in the registry test.
3. Add the corresponding entry in
   `web/src/lib/solo/referenceSources.ts` and its provider file. Verify the
   picker, reference text, permissions, and the HTTP and MCP contracts.
