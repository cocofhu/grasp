# Agent backend code adapters

## Capability

The runtime module owns the `agent-backends` seam in `architecture.json`.
The adapter contract maps an Agent’s `acpBackend` to its constructor. Tool capabilities, config paths, labels and authentication
metadata come from the coding tool descriptions and their generated
projections.

## Roles

| Role | Package | Responsibility |
| --- | --- | --- |
| Definition | `plugins/sandbox/runtime/api` | Named backend keys, typed construction contract and ordered registry |
| Providers | `plugins/sandbox/runtime/adapter/{cursor,claudecode,codebuddy,trae,opencode,codex,deepseekharness,kimicode}` | Bind the runtime's existing ACP constructor to the eight supported backend keys |
| Assembly | `plugins/sandbox/runtime/module.go` | Register each backend adapter in the order used by the contract suite |

`Build(ctx, create)` passes a backend key and the caller’s context to the supplied constructor. The adapter returns the provider created by that constructor.

## Contract tests

`adaptertest.RunContractTests` checks the selected name, context, one
constructor call and the exact returned instance. Each backend runs the
contract. `TestRegisteredAgentAdaptersRunContracts` covers every name in the
construction order and checks it against the generated tool data.
The Agent E2E suite exercises the CLI transport and model switching paths.

## Add an adapter

1. Add the code adapter under `plugins/sandbox/runtime/adapter`. Use the shared ACP
   construction for an Agent with the same runtime behavior.
2. Register it in `runtime/module.go` and list its package in the module and
   seam entries in `modules/runtime.json` and `architecture.json`. Keep declarative tool information in
   the coding tool descriptions.
3. Run the shared contract in the provider package and extend registry
   coverage. Verify code generation, runtime tests, archguard and Agent E2E.
