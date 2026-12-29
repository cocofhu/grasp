# Built-in MCP tools

## Capability

Each business plugin supplies the actions, session requirements and localized declarations of its own MCP tools. The application selects contributors at build time.

## Roles

The [Agent tool API](../../agent/api/tool/tool.go) defines the invocation and handler signatures for producers. [Registry](registry.go) freezes the handler table used for both discovery and invocation. The [generated list](../host/tools_gen.go) binds the host to each selected tool package. [Assembly](../host/module.go) checks the registered tool names against the manifest and rejects missing or extra bindings. Providers declare their own inputs and may request a narrow host interface.

- [Conversation](../../conversation/tools/tools.go) owns questions, forms and history.
- [Agent execution](../../agent-loop/tools/tools.go) owns side chat creation, discovery, text delivery and message history within the current workspace.
- [Preview](../../preview/tools/tools.go) owns application port and external URL registration.
- [Artifacts](../../artifact/tools/tools.go) owns the catalog, file transfer and artifact preview.
- [References](../../reference/tools/tools.go) owns pinned reference reads.

## Runner access

The Runner exposes `get_history`, session collaboration, artifact tools and `read_reference` where installed. The [host](../host/platform.go) intersects this list with live turn grants for discovery and invocation. The Server resolves the conversation from the stored grant and requires the session path to match. Questions and forms stay on the Gateway path. Local diagnostic scopes cannot authorize a Runner request.

For `register_artifact` and the path form of `send_artifact`, the Runner opens a workspace file and sends its length and raw bytes as `application/octet-stream` on the restricted listener. The base64url JSON-RPC envelope in `X-Grasp-Artifact` carries the authorized tool name, operation ID, file name, SHA-256 and an optional send caption. The host checks the named tool's grant. Only these two tools accept streams. The ID form of `send_artifact` uses JSON, requires an exact revision and never uploads a file. Both forms bind delivery to the original turn and operation.

## Contract tests

Each package runs the [shared contract](../toolregtest/contract.go) for metadata and invocation scope. The production registry verifies selected tools against grants. Unselected names fail discovery and direct dispatch even if sent in a grant.

## Add a provider

Declare the tools in plugin.yaml and implement Bind in the plugin's tools package. New providers inherit the mcp-tools import checks. Bind can receive a local Inputs value as its final argument. Installation happens after feature construction. Run the generator and verify discovery, explicit grants, direct dispatch and removal in the product profiles.
