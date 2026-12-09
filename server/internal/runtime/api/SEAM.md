# Agent backend code adapters

## Capability

The runtime module owns the `agent-backends` seam in `server/architecture.json`.
The seam constructs the execution provider for the Agent's existing
`acpBackend`. Tool capabilities, config paths, labels and authentication
metadata come from the coding tool descriptions and their generated
projections.

## Roles

| Role | Package | Responsibility |
| --- | --- | --- |
| Definition | `internal/runtime/api` | Named backend keys, typed construction contract and ordered registry |
| Providers | `internal/runtime/adapter/{cursor,claudecode,codebuddy,trae,opencode,codex,deepseekharness,kimicode}` | Bind the runtime's existing ACP constructor to the eight supported backend keys |
| Assembly | `internal/runtime/module.go` | Register each adapter explicitly and build one execution provider per backend |
| Consumer | `internal/runtime/registry.go` | Resolve the Agent profile and dispatch through the current execution and session interfaces |

`Build(ctx, create)` supplies the backend key to the same ACP provider
constructor. The runtime supplies its Host and Options through the constructor.
Each backend keeps its own provider, manager and live sessions. They use the
same shared workspace coordination as before. Profile reads, inherited model
selection, missing-backend errors and the optional review, recovery and
visitor capabilities stay in the runtime dispatch.

## Contract tests

`adaptertest.RunContractTests` checks the selected name, context, one
constructor call and the exact returned instance. Each backend runs the
contract. `TestRegisteredAgentAdaptersRunContracts` covers every name in the
construction order and checks it against the generated tool data.
`TestProviderRegistryKeepsBackendInstances` drives the production profile
lookup for all eight backends and exercises stable instances and independent
managers. The Agent E2E suite exercises the existing CLI transport and
switching paths.

## Add an adapter

1. Add the code adapter under `internal/runtime/adapter`. Use the shared ACP
   construction for an Agent with the same runtime behavior.
2. Register it in `runtime/module.go` and list its package in the module and
   seam entries in `server/modules/runtime.json` and `server/architecture.json`. Keep declarative tool information in
   the coding tool descriptions.
3. Run the shared contract in the provider package and extend registry
   coverage. Verify code generation, runtime tests, archguard and Agent E2E.
