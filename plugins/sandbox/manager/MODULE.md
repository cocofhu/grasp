# Sandbox operations

## Context

Sandbox and execution.

## Responsibilities

[resident.Service](resident/sandbox.go) owns project admission, startup, guest recovery, external activity and live chat connections. This module defines its own [launch](launch.go), [reclaim](reclaim.go), [resume](resume.go) and [removal](remove.go) inputs. The sandbox domain stores allocation facts independently of the gateway. The chat service owns conversations and queued messages. Workspace management owns Git worktree identities and validates them before a restored guest can be used.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

Project allocation stays on the default pool. [Startup reconciliation](startup_reconcile.go) can settle an observed guest even when other pools are offline. Only a complete inventory for the relevant pool can establish absence. Unqualified reservations require a complete inventory across pools.

[ProjectSandbox and AcquireProject](resident/project.go) allocate one shared environment and give Git operations a bounded lease. [BindChat, RunChat and CloseChat](resident/session_bridge.go) resolve the selected Agent and operate on an individual chat. The [launcher](launch.go) prepares the Agent’s own configuration and credentials. The [MCP filter](launch_mcp.go) reserves the platform namespace. The launcher provides `grasp-runner mcp --stdio` for compatibility. A Worker with turn-scoped native tools replaces just this managed transport. Binding includes only the authorized public tool descriptions from the installed registry. Only the original private Turn start carries the platform endpoint and bearer to the Runner. The [resident configuration](resident_config.go) selects the same settings and MCP servers for launch and reconnect. MCP tool descriptions and platform instructions are in English.

On a [chat wake](resident/project_recovery.go), the manager pins the running guest and checks whether this chat has a released Turn connection on the same launch. A successful Ping replaces the separate bridge login and readiness handshake. A missing or unresponsive connection takes the full readiness path. Both paths verify workspace ownership and perform normal chat authorization before dispatch.

The [archive store](../../storage/objectstore/store.go) saves compressed workspaces in an S3-compatible bucket. [Recovery](recovery_archive.go) records, verifies and prunes restore points. The size limit counts retained worktrees. Closing one chat never archives its shared sandbox.

[Project access](resident/project.go) probes an existing allocation before taking a shared lease. When the provider has paused the guest, recovery checks its status again under the project lock. Concurrent callers reuse the restored guest. Each reader verifies the live allocation after acquiring its lease. A [bridge readiness check](resident/project_recovery.go) holds that lease through the handshake, leaving the project lock available to sibling chats. A failed probe reports the error to its caller and leaves the shared guest state intact.

Closing a chat during snapshot suspension records its old binding ID on the sandbox. Resume releases these bindings before publishing readiness. The periodic reconciler retries outstanding releases on rediscovered running guests. A pending ID cannot bind again. A chat never performs cleanup on behalf of another chat when binding. Only confirmed releases are removed from storage. Closing a live chat pins the guest with a shared workspace lease during remote I/O. Other chats can still submit messages and bind while that lease excludes a destructive save or release.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `agentcatalog`
- `audit`
- `conversation`
- `gateway`
- `installation`
- `mcp`
- `modelconfig`
- `projects`
- `runtime`
- `sandbox`
- `tokenledger`
<!-- END GENERATED: allowed dependencies -->

## Invariants

[ConfirmTurn](resident/session_bridge.go) uses the idle stream of the same chat activation or checks the committed receipt through the authorized binding. A failed exchange can detach its own client only. It never wakes a guest, prepares a new Worker or requests another inference.

The server checks the live project worktrees before starting a save and repeats the check after a file archive completes. A failed check keeps the guest running so the user can correct the checkout.

File release requires the bound Gateway to advertise `guardedFileStop`. The controller checks this capability before requesting a ticket. Recovery may finish a recorded release intent. Observing an exited guest during resume only updates its state. A stopped container can still hold the only usable copy of its workspace.

A new file archive stays pending cleanup until the final activity and file checks pass. The same database update publishes the restore point, saves its workspace stamp and records the release intent. A rejected archive cannot displace an earlier restore point. Before confirming a file release the controller makes the dedicated guest workspace mount read-only, then compares the stored stamp again. An open writer or an unsupported mount prevents destruction. The mount stays read-only across an uncertain confirmation until a new preparation fences that request. When retrying a failed stop, the controller checks the provider state first. If the original guest is still running, new activity, a changed or absent stamp, or an unavailable archive cancels that release. The next stop must take a fresh backup.

A project launch contains only shared settings and repository credentials. The server prepares an Agent’s environment, model, tools and private configuration home on each chat binding. A missing grant leaves the platform tool list empty. A close revokes only that chat. The project recovery lock protects changes to the guest lifecycle and Git setup. Independent chat turns can run concurrently in the same directory.

Idle suspension checks every active conversation, external connection and guest job. The primary database clock timestamps model activity, startup, resume and the end of keep-alive. Both the idle scan and the final check under the workspace writer use that clock. A failed activity probe blocks release. Snapshot providers can suspend automatically. File-backed providers save a verified workspace archive on explicit suspension and restore the archive before publishing readiness. Interrupted saves leave the original guest intact. The [startup reconciler](startup_reconcile.go) adopts an interrupted allocation by its gateway correlation name. New and retried creates reserve capacity with a 90-second lease. The creating controller renews it every 30 seconds until the request settles. Startup and periodic inventory checks can take over an expired lease. A late create response can release a guest only after verifying its managed gateway ID, correlation name and lack of a current owner. The controller records pending cleanup under the capacity lock before contacting the gateway. Startup and periodic checks retry failed inventory and deletion requests. The reconciler records uncertain allocations before probing, retries incomplete observations separately from live launches and notifies every starting chat after readiness or confirmed failure. A missing create response alone cannot authorize another guest.

## In-process state

The live registry maps a conversation ID to its current ACP client. Codex credential refresh uses a chat key and the private configuration path. The [sandbox store](../records/MODULE.md) preserves guest status and recovery points. An application restart recreates chat connections on demand. [Proxy access](resident/sandbox_view.go) resolves the current session endpoint once per request. An IDE request uses the adapter from the guest it just attached or restored.

## Tests

Run `go test ./plugins/sandbox/manager/...` from the repository root for lifecycle and failure tests. [TestProjectIntegration](resident/project_integration_test.go) uses an isolated Docker Gateway (pool ID `local`), two local Git repositories, nested worktrees, real Codex and OpenCode processes and a local model fixture. Set `GRASP_PROJECT_E2E=1`, `GRASP_LIVE_GATEWAY=http://127.0.0.1:8090`, `GRASP_GATEWAY_SECRET` and `GRASP_RUNTIME_BUNDLE`, then run `go test ./plugins/sandbox/manager/resident -run '^TestProjectIntegration$' -count=1 -timeout=6m`. The test creates and tears down its own guest.
