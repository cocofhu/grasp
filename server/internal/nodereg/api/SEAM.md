# Workflow node types

## Capability

`internal/nodereg` owns the `node-types` seam in `server/architecture.json`.
One ordered registry supplies the specifications used by graph validation,
the node palette, the manifest generator, and the Engine.

## Roles

| Role | Package | Responsibility |
| --- | --- | --- |
| Definition | `internal/nodereg/api` | Named workflow node type, specification, ordered registry, visit operations and ordinary results |
| Providers | `internal/nodereg/provider/{input,output,setvar,branch,agent,humangate}` | Existing execution decisions and outputs for the six node types |
| Assembly | `internal/nodereg/module.go` | Explicitly registers Input, Output, Set Var, Branch, Agent, and Human Gate in palette order |
| Engine | `internal/engine` | Binds the current visit, persists results, owns Agent state, and handles recovery and transitions |
| Graph and front-end consumers | `internal/nodereg`, `cmd/gen-nodereg` | Validate the stored node name and emit the same node manifest |

The persisted selector is `graph.nodes[].type`. A provider executes the visit
using `Execute(ctx, visit)`. Operation callbacks expose the current expression
context, variable writes, output card builder, Gate record, or Agent adapter
as needed. The Engine uses the original run and node for those operations.
A simple result contains its Markdown, output map, outlet, and pause state.
The Agent path keeps the full execution-specific result in the Engine through
automatic execution, verdict evaluation, and review. Schema and tool
definitions continue through the original manifest generator.

## Contract tests

`noderegtest.RunContractTests` checks the specification and established
execution behavior. Cases include input overwrite, output card numbering and
filtering, ordered variable writes and fallback, the first matching branch,
Gate lookup and creation decisions, and the Agent's Clarify, automatic, and
review paths. Each provider runs the suite. The production registration test
runs it for every registered type in the expected order. Engine tests keep the
real JSON, database, Agent execution, and recovery cases covered.

## Add a provider

1. Add the persisted node type and a provider implementation for its
   specification and execution.
2. Register it in `nodereg/module.go`. Add its package to the module and seam
   entries in `server/modules/nodereg.json` and `server/architecture.json`.
3. Run the shared contract from the provider test and include the new name in
   the production registry test.
4. Run `go generate ./internal/nodereg` from `server/` and verify the manifest,
   Engine execution, and archguard.
