# Reference sources

## Capability

Search, resolve, describe, pin and read a reference within its authorized
conversation. The `reference` module owns the
`reference-sources` seam in `architecture.json`.

## Roles

| Role | Package | Responsibility |
| --- | --- | --- |
| Definition | [`reference/api`](source.go) | Source operations, caller scope, registry, and display metadata |
| Provider | [`source/conversation`](../../../plugins/reference/parts/conversation/source/source.go) | Sessions, snapshot anchors, and history |
| Provider | [`parts/github`](../../../plugins/reference/parts/github/source/source.go) | Issues and pull requests share a search lane. Discussions have a dedicated lane. |
| Provider | [`source/artifact`](../../../plugins/reference/parts/artifact/source/source.go) | Artifact display; search, version pins and file reads come from the plugin's [`parts/artifact/actions.go`](../../../plugins/reference/parts/artifact/actions.go) over the `artifactapi.References` capability |
| Consumer | [`reference`](../../../plugins/reference/module.go) | Select the source, deduplicate, and assign local handles |
| Consumer | `conversationops/session`, `history` and `handlers` | Validate caller scope and use the registered operations on the existing entrances |
| Consumer | [`http.go`](../../../plugins/reference/http.go) | Serve the search routes the core resolves scope for, read through `plugin.ClaimFrom[Scope]` |
| Consumer | `mcp` | Authorize the current endpoint and pass the attached reference to the conversation reader |
| Composition | `cmd/grasp` | Provide the core capabilities (`artifactapi.References`, `hostingapi.GitHubReferenceCapability`, `conversationapi.References`, `conversationapi.ReferenceHistory`), load the plugin, and obtain the registered service with `Bind` |

The plugin fills the `Implementation` slot of the plugin host. Without the
plugin, `Bind` returns a service that keeps plain conversations working and
reports reference requests as unavailable.

The profile selects sources from the plugin manifest. Issue and PR use the same
search implementation, counts and case-folded target key. Discussion has a
separate search lane and key. The session, artifact and GitHub adapters resolve the selected data and check access before returning it.

## Contract tests

Each provider runs `referencetest.RunContractTests` for candidate shape,
invalid input errors, read authorization, cursor and context forwarding, and
both language declarations. `TestSourceContributedThroughConstructor` checks the
same contract from the production registry. HTTP and MCP integration tests
cover the repository scope and credential selection, attached versions,
snapshot cursors and session history authorization.

## Add a provider

1. Create a source package and declare its target handling, search lane,
   display policy, and data operation bindings.
2. Return source contributions from the family's Install function and list the
   part in the plugin manifest and the required profiles. Declare the provider
   in the architecture manifest and run its shared contract.
3. Export the sources in the corresponding web/parts file. Verify the picker,
   reference text, permissions, and the HTTP and MCP contracts.
