# Sandbox operations

## Context

Sandbox and execution.

## Responsibilities

[`resident.Service`](resident/sandbox.go) owns the live connections, activity
counters and locks for Solo and workflow sessions. The session layer requests
a resident, switches the Agent on that resident and reconnects it after an
idle pause. The workflow engine reads execution progress from the Run store.

Sandbox log requests use the running workload or its archive. The gateway
receives the original request context.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

`PreviewAgentLanguage` asks Solo for its saved language or Run for the frozen node or shared-run language. The original fallback applies when neither scope yields a language.

`resident.New` builds the service used by HTTP and the session layer.
Solo owns the session queue and the conversation.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `agentcatalog`
- `artifact`
- `mcp`
- `modelconfig`
- `run`
- `runtime`
- `sandbox`
- `solo`
- `soloflow`
- `tokenledger`
- `workspace`
- `workspacechanges`
<!-- END GENERATED: allowed dependencies -->

## Invariants

The individual operations below preserve their existing ordering, error, and lock semantics.

The [Artifact file-save unit of work](artifact_file.go) locks the Run
namespace or its Sandbox fallback before delegating to the Artifact revision
writer. The named artifact lock and the workflow attribution read for new
records share that transaction.

The [Artifact file delivery unit of work](file_delivery.go) inserts the
receipt first. A new receipt updates the Run delivery flags or appends to
the Solo reply in the same transaction.

## In-process state

The resident service owns the live connection registry, activity counters and
the per-resident locks. Persisted guest identity, recovery points and archives
remain in the [Sandbox record store](../sandbox/MODULE.md).

The composition root reconciles residents before starting `resident.Sweeper`.
The first sweep follows a 30-second interval. Draining cancels the sweep under
the existing Sandbox lifetime.

## Tests

Run `go test ./internal/sandboxops/...` from `server/`.

## Solo MCP scope

`BindScope` registers the existing sandbox authorization source on the same
MCP Host the server uses for workflow tools. Sandbox activates the Solo scope
after creating its row and before starting the Agent. Teardown releases only
the Solo namespace. The Solo turn reads and clears questions followed by forms
from that same Host.

Run the scope lifetime and pending ask contracts with
`go test ./internal/sandboxops/resident ./internal/soloflow/session -run 'TestSandboxScopes|TestSoloReplyKeepsQuestionsRaisedThisTurn'`.

## Resident Codex logins

`CodexResidents` uses the shared login Hub to install the login copy,
register the resident, and align and retry its turns. Sandbox publishes the
new resident before attaching its registration. With no Hub the auth file
still contains the token-free sandbox copy.

Verify with `go test ./internal/sandboxops/... -run 'TestCodex|TestInstallLiveCodex|TestLiveCodex'`.

## Resident launch and transport

`Launcher` assembles the Sandbox specification and derives the binding
fingerprints from the current Agent, selected credentials and authored
repository settings. It uses the Runtime clone loop with the same project
inputs. The environment provenance, ConfigHome and prepared bundle stay with
the actual launch.

`CreateResident` owns Gateway creation, readiness and the first ACP
connection. `ReconnectResident` reattaches the saved workload and syncs its
configuration and helpers. Sandbox owns recovery decisions, the per-resident
lock, live publication and persisted state. Solo reads the applied model and
configuration directory through those same locked state methods.

Verify the preparation, readiness and reconnect contracts with
`go test ./internal/sandboxops/resident -run 'TestSandboxLaunchPreparedSpec|TestSandboxOnReadySees|TestLiveBinding'`.

## Resident removal

`Remover` holds the same per-resident lock while it archives and releases
the workload, prunes its recovery points, and asks Sandbox to remove the row.
Sandbox owns the record and cleanup markers. A failed final row deletion
keeps the released cleanup record and the existing scope. The Solo hook
still runs at the original point in teardown.

Verify with
`go test ./internal/sandboxops/resident ./internal/handlers -run 'TestSandboxDeleteFailure|TestM4SandboxDestroyContract'`.

## Save and release

`Reclaimer` checks the attached workspace, saves and verifies a recovery
point where required, and releases the workload through Gateway. Sandbox
holds the per-resident lock, checks admission, and records saving, releasing
and stopped on the original database. Durable release retries verify the
saved point before repeating the same Gateway Stop.

Verify with
`go test ./internal/sandboxops/resident ./internal/handlers -run 'Test.*(Reclaim|Recovery|Stop|Cleanup)'`.

## Resume and restore

`Resumer` observes the workload and chooses the existing Gateway attach,
native resume, or prepared file recovery path. Sandbox reconciles durable
release intent first and retains the same capacity transaction and final row
writes. The original recovery point is verified before the app may start a
workload, and an interrupted save can reattach to the original guest.

Verify with
`go test ./internal/sandboxops/resident -run 'Test.*(Resume|Restore|Recovery|Release|SharedCapacity)'`.

## Node observation and desktop

The Sandbox record owner selects the run node or shared resident and provides
the original archive lookup. `ObserveRunNode` checks the live workload and
returns its view. A live log read failure keeps the same HTTP error shape.

`Desktop` applies status, control and clipboard operations to the resident's
existing ACP connection. HTTP keeps session and Solo ownership checks before
desktop access.

Verify with
`go test ./internal/sandboxops/resident ./internal/handlers -run 'Test.*(M4|Desktop|SandboxLog|SandboxViewForRunNode)'`.

## Terminal access

Sandbox resolves the resident row and applies the existing rules for waking a
workspace. `OpenTerminal` checks the resulting Gateway status and opens the
remote PTY with the same resident token. The HTTP handler keeps the original
WebSocket handshake, PTY frames and activity updates.

Verify with `go test ./internal/sandboxops/resident ./internal/handlers -run 'Test.*(Terminal|SandboxProxy|SandboxBundle|SandboxVNC|DesktopAudio)'`.
