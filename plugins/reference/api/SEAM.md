# Reference sources

## Capability

Search, resolve, describe, pin and read a reference within its authorized
conversation. The `reference` module owns the
`reference-sources` seam in `architecture.json`.

## Roles

| Role | Package | Responsibility |
| --- | --- | --- |
| Definition | [`reference/api`](source.go) | Source operations, caller scope, registry, and display metadata |
| Provider | [`source/conversation`](../parts/conversation/source/source.go) | Sessions, snapshot anchors, and history |
| Provider | [`parts/github`](../parts/github/source/source.go) | Issues and pull requests share a search lane. Discussions have a dedicated lane. |
| Provider | [`source/artifact`](../parts/artifact/source/source.go) | Artifact display, search, version pins and file reads come from the plugin's [`parts/artifact/actions.go`](../parts/artifact/actions.go) over the `attachments.ReferenceAccess` capability |
| Consumer | [`reference`](../module.go) | Select the source, deduplicate, and assign local handles |
| Provider | [Agent Loop history](../../agent-loop/history/internal/app/history.go) | Check the live destination and find the handle on a user message in the current context |
| Consumer | [Turn loop](../../agent-loop/execution/references/) | Prepare, pin and describe user selections |
| Consumer | [HTTP routes](../routes/routes.go) | Scope searches to the authenticated subject and serve authorized file downloads |
| Consumer | [Reference tools](../tools/tools.go) | Check the live MCP bearer and request a page by handle |
| Composition | [Generated bindings](../../../cmd/grasp/plugins_gen.go) | Install only the selected sources and inject the resulting services into each entry point |

The [entry point](../plugin.go) returns `Outputs.Search`, `Outputs.Reader` and
`Outputs.References` through the [conversation contracts](../../conversation/records/api/chatref/reference_service.go).
Every page and download resolves the saved handle again. The registry looks up the
stored kind before passing the target and anchor to the source. The optional
[`Entry.File`](registry.go) resolves an authorized revision for file delivery.
Without the plugin, Agent Loop uses `chatref.Unavailable()` to keep plain conversations working.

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
2. Return source contributions from the family's `Install(Inputs) ([]api.Contribution, error)` function and list the
   part in the plugin manifest and the required profiles. Declare the provider
   in the architecture manifest and run its shared contract.
3. Export the sources in the corresponding web/parts file. Verify the picker,
   reference text, permissions, and the HTTP and MCP contracts.
