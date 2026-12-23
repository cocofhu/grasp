# Built-in MCP tools

## Capability

Each business plugin supplies the actions, session requirements and localized declarations of its own MCP tools. The application selects contributors at build time.

## Roles

The [Agent tool API](../../agent/api/tool/tool.go) defines the invocation and handler signatures for producers. [Registry](registry.go) freezes the handler table used for both discovery and invocation. The [generated list](../host/tools_gen.go) binds the host to each selected tool package. [Assembly](../host/module.go) checks the registered tool names against the manifest and rejects missing or extra bindings. Each provider has an explicit host interface.

- [Conversation](../../conversation/tools/tools.go) owns questions, forms and history.
- [Projects](../../projects/tools/tools.go) owns workspace creation.
- [Agent execution](../../agent-loop/tools/tools.go) owns handoff and preview.
- [Artifacts](../../artifact/tools/tools.go) owns the catalog, file transfer and artifact preview.
- [References](../../reference/tools/tools.go) owns pinned reference reads.

## Contract tests

Each package runs the [shared contract](../toolregtest/contract.go) for metadata and invocation scope. The production registry verifies selected tools against grants. Unselected names fail discovery and direct dispatch even if sent in a grant.

## Add a provider

Declare its tools in plugin.yaml, implement Bind in its tools package and list the package in the mcp-tools seam in architecture.json. Run the generator and verify the product profiles.
