# Sandbox operations

`cmd/server` installs `RunRegistry` in the Runtime provider. It connects the
provider's reservation, registration, retirement, recovery and log archive
capabilities to the same Sandbox service. The provider waits on the shared
capacity error exposed by `sandbox/api`.

The existing Sandbox service owns the live residents, activity counters and
their locks during this step. It also keeps the reservation transaction,
placeholder adoption and active-name update in their existing order. The
registry calls that service through the operation interface in
`run_registry.go`.

The Sandbox log endpoint calls `ReadSandboxLog` to read a running workload
or its archive. The gateway receives the original request context. Sandbox
owns the record and archive lookup on the existing database connection.

Run the registration contract with
`go test ./internal/services -run '^TestRunSandboxRegistryAdoptsReservedRow$'`.

## Isolated preview chats

The preview WebSocket uses `GuestChat`. `Guest` creates, connects and closes
the visitor's bridge chat using the existing Sandbox manager. It applies
skills in the resident's frozen language and gives each turn temporary
attachment storage. The Sandbox service reads the resident's home and config
root under its existing lock and records each turn on the original owner.

Run the connection, skills, attachment and attribution contracts with
`go test ./internal/services -run 'TestOpenPreviewGuest|TestPreviewGuest'`.

## Solo MCP scope

`BindScope` registers the existing sandbox authorization source on the same
MCP Host the server uses for workflow tools. Sandbox activates the Solo scope
after creating its row and before starting the Agent. Teardown releases only
the Solo namespace. The Solo turn reads and clears questions followed by forms
from that same Host.

Run the scope lifetime and pending ask contracts with
`go test ./internal/services -run 'TestSandboxScopes|TestDestroyRunSandboxLeavesWorkflowMCPToEngine|TestSoloReplyKeepsQuestionsRaisedThisTurn'`.

## Workflow sandbox recovery

`RunRecovery` assembles the provider's recovery input from the Run's frozen
graph, variables and latest applied visit. It uses the existing Agent and
model lookup at the point the visit requires it. Sandbox keeps the recovery
locks, backup record and gateway calls.

## Resident Codex logins

`CodexResidents` uses the shared login Hub to install the login copy,
register the resident, and align and retry its turns. Sandbox publishes the
new resident before attaching its registration. With no Hub the auth file
still contains the token-free sandbox copy.

Verify with `go test ./internal/services ./internal/sandboxops -run 'TestWorkflowColdRecovery|TestCodex|TestInstallLiveCodex|TestLiveCodex'`.
