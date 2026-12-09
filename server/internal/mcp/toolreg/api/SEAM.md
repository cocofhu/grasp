# Built-in MCP tools

## Capability

Register the declarations and actions exposed by the run-scoped grasp-tool
JSON-RPC server. The `mcp` module owns `mcp-tools` in `server/architecture.json`.

## Roles

| Role | Package | Responsibility |
| --- | --- | --- |
| Definition | [`toolreg/api`](registry.go) | Provider and tool names, registration, localized declarations, and the action signature |
| Provider | [`provider/artifact`](../provider/artifact/tools.go) | Text artifacts and the image upload operation used by the sandbox CLI |
| Provider | [`provider/history`](../provider/history/tools.go) | Run history, conversation history, and pinned references |
| Provider | [`provider/interaction`](../provider/interaction/tools.go) | Clarification questions and forms |
| Provider | [`provider/plan`](../provider/plan/tools.go) | Plan documents and status |
| Provider | [`provider/structured`](../provider/structured/tools.go) | Structured workflow artifacts |
| Provider | [`provider/preview`](../provider/preview/tools.go) | Preview registration |
| Provider | [`provider/outcome`](../provider/outcome/tools.go) | Node completion |
| Provider | [`provider/file`](../provider/file/tools.go) | File and artifact transfers |
| Provider | [`provider/page`](../provider/page/tools.go) | Browser page reads and actions |
| Provider | [`provider/live`](../provider/live/tools.go) | Live progress updates |
| Consumer | [`mcp`](../../rpc.go) | List visible tools, dispatch calls, and record the existing audit events |

[`mcp/module.go`](../../module.go) binds the existing host actions and
registers all ten providers when a host is constructed. Each provider supplies
the tool names, declaration factories and action bindings for its domain.
The host applies the existing run, capability, language and connection
rules in the existing list order. The bound operations enforce authorization
and own their error responses. The CLI image upload can be called with an
authorized run token and has no list declaration.

## Contract tests

Each provider calls [`toolregtest.RunContractTests`](../toolregtest/contract.go)
to validate both language declarations and verify that invoking a registered
action forwards its scoped input and returns its result. The production
registry test checks the same declaration contract for each registered
provider and verifies the 40 listable and 41 callable tools. The JSON-RPC
snapshots also cover workflow and Solo listing, authorization, scope and
error responses at the server entry point.

## Add a provider

1. Declare the tools in a domain package under `toolreg/provider`. Supply
   their group, localized metadata, and actions with `context.Context` first.
2. Register the provider from `mcp/module.go` with a typed key and add its
   directory to the `mcp-tools` seam in `server/architecture.json`.
3. Run the shared contract from the provider package and include its key
   in the production registry test. Exercise visibility and scoped dispatch
   through JSON-RPC and run archguard.
