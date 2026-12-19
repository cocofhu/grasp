# Reference sources

## Capability

Search, resolve, describe, pin and read a reference within its authorized
conversation. The `reference` module owns the
`reference-sources` seam in `server/architecture.json`.

## Roles

| Role | Package | Responsibility |
| --- | --- | --- |
| Definition | [`reference/api`](source.go) | Source operations, caller scope, registry, and display metadata |
| Provider | [`source/conversation`](../../../../plugins/reference/server/source/conversation/source.go) | Sessions, snapshot anchors, and history |
| Provider | [`source/githubissue`](../../../../plugins/reference/server/source/githubissue/source.go) | Issues and the shared GitHub lane |
| Provider | [`source/githubpr`](../../../../plugins/reference/server/source/githubpr/source.go) | Pull requests and the shared GitHub lane |
| Provider | [`source/githubdiscussion`](../../../../plugins/reference/server/source/githubdiscussion/source.go) | Discussions and their own query lane |
| Provider | [`source/artifact`](../../../../plugins/reference/server/source/artifact/source.go) | Artifact display; search, version pins and file reads come from the plugin's [`artifact_actions.go`](../../../../plugins/reference/server/artifact_actions.go) over the `artifactapi.References` capability |
| Consumer | [`reference`](../../../../plugins/reference/server/module.go) | Select the source, deduplicate, and assign local handles |
| Consumer | `conversationops/session`, `history` and `handlers` | Validate caller scope and use the registered operations on the existing entrances |
| Consumer | [`http.go`](../../../../plugins/reference/server/http.go) | Serve the search routes the core resolves scope for, read through `plugin.ClaimFrom[Scope]` |
| Consumer | `mcp` | Authorize the current endpoint and pass the attached reference to the conversation reader |
| Composition | `cmd/server` | Provide the core capabilities (`artifactapi.References`, `hostingapi.GitHubReferenceCapability`, `conversationapi.References`, `conversationapi.ReferenceHistory`), load the plugin, and obtain the registered service with `Bind` |

The plugin fills the `Implementation` slot of the plugin host. Without the
plugin, `Bind` returns a service that keeps plain conversations working and
reports reference requests as unavailable.

The module registers all five sources explicitly. Issue and PR use the same
search implementation, counts and case-folded target key. Discussion has a
separate search lane and key. The session, artifact and GitHub adapters resolve the selected data and check access before returning it.

## Contract tests

Each provider runs `referencetest.RunContractTests` for candidate shape,
invalid input errors, read authorization, cursor and context forwarding, and
both language declarations. `TestRegisteredSourcesRunContract` checks the
same contract from the production registry. HTTP and MCP integration tests
cover the repository scope and credential selection, attached versions,
snapshot cursors and session history authorization.

## Add a provider

1. Create a source package and declare its target handling, search lane,
   display policy, and data operation bindings.
2. Register its named kind in `plugins/reference/server/module.go` and list the provider in
   `server/modules/reference.json` and `server/architecture.json`. Run the shared contract from the source package and
   include its kind in the registry test.
3. Add the corresponding entry in
   `plugins/reference/web/source/index.ts` and its provider file. Verify the
   picker, reference text, permissions, and the HTTP and MCP contracts.
