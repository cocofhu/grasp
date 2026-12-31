# Sandbox gateway client

## Context

Sandbox and execution.

## Responsibilities

Provide gateway, SSH, browser and ACP clients for project environments. The [worktree adapter](worktree.go) implements checkout operations. The optional [workspace changes plugin](../../workspace-changes/internal/app/workspace_changes.go) uses [script streams](script_stream.go) to capture Git trees. Build private Agent configuration trees from explicit settings.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

[Pool configuration](gateway_connections.go) binds each stable ID to its HTTP(S) origin, trust roots and bearer credential. The project service supplies an authorized pool for new allocations. Only an unspecified choice uses the default. The client resolves the saved pool-qualified ID on every lookup and resume, even if two providers return the same native ID. [Service adapters](services.go) require the current launch and the owning Gateway's online report. Each named connection uses a private HTTP upgrade and the same pool's credential. The Gateway alone maintains the Runner session.

[Workspace recovery](workspace_writer.go) opens named SSH streams with a
private writer while retaining the launch binding for routing and host key
checks. Losing the launch or the writer closes the streams. Server verifies
the saved paths and guest root before consuming the writer and resuming
ordinary services. [File recovery](restore_workspace.py) locks the mounted
workspace and stages each archive directly on both target mounts. Only a
successful extraction of both `source/` and `workspace/` by the current
attempt can publish. A shared receipt lets retries preserve later edits.
The two-root format requires a fresh installation.

[Inventory](inventory.go) separates a missing sandbox from an unavailable pool. Read-only requests observe the current Runtime binding without creating listeners. A full inventory can retire a disconnected binding missing from that pool if the listener still matches the one observed before the request. Filtered responses, failed queries and disconnects alone cannot retire a binding.

[Input publication](project_inputs.go) submits a complete launch to the [shared bundle store](../records/api/storage/bundles.go). The [private reader](inject_bundle.go) serves GET and HEAD to Gateways on a separate listener after checking owner, grant and digest. Guests receive a separate ticket for one pool, instance, allocation and immutable manifest. The pool resolves each file through its configured reader origin. Losing the writer before sending a [resume request](resume.go) revokes that launch's grant. If a create or resume reply is lost, the guest can still fetch the original inputs until expiry. [Repository inputs](repository_env.go) prepare the checkout environment independently of connection management.

[Spec.ForProject, OpenChat and CloseChat](project_chat.go) separate guest lifecycle from chat configuration. [Chat scope](acp/chat_scope.go) carries the chat ID and binding generation. The [configuration entry point](config_home.go) supplies the host base directory. The [builder](confighome/builder.go) stages user files and authorized MCP transports for the selected provider. Each Agent supplies its own AGENTS.md. The launcher stages the resolved files once, including selected skill directories and custom rules. It reads native account settings from this same snapshot before applying provider changes. The [compatibility chain](confighome/compatibility.go) applies common settings and then the selected CLI formats to the staged copy. Claude Code and CodeBuddy import AGENTS.md from their own instruction files. [Configuration packaging](config_home_tar.go) archives the tree for the same bootstrap batch as Git and Runtime.

[ApplicationDialer](manager.go) validates the application port and inspects the pool-qualified allocation without creating listeners. It captures the current online launch. Each invocation opens a separate Application stream through [the launch lifecycle](runtime_stream.go). Preview owns the chat registration and chooses the permitted port.

The editor dialer captures the authorized launch. Login, HTTP and WebSocket requests each open a new IDE stream. Editor support comes from an online, bound Runner. The built-in terminal opens a Terminal stream after the project ownership and recovery checks. The Runner dispatches it to a dedicated OpenSSH child. Neither service accepts a host or port.

[Command execution](ssh.go), file transfers and leased SSH forwards open [individual streams](runtime_stream.go) on demand. A saved pool-qualified ID selects the Gateway client. The launch binding scopes the stream and the SSH host key pin across Runner reconnects. A replacement launch or pool shutdown closes pending and active connections. Cancelling the dial context after authentication leaves the connection under the caller's control.

Command execution uses SSH by default. An optional executor handles rendered commands and streams for a single manager or a standalone sandbox. Interactive SSH authentication stays on the SSH connection and never passes credentials to the executor.

[Desktop streams](desktop.go) use the observed pool-qualified ID and launch for the display startup script and each connection to the fixed Desktop and Browser services. The browser plugin selects the RFB or PCM path and handles CDP discovery and upgrade. Only Session retains a local listener.

[Worktree operations](worktree.go) prepare and verify managed checkouts, compare branches and apply reviewed merges. [Setup](worktree_setup.go) copies explicitly included local files and runs owner-configured commands. [Removal](worktree_removal.go) checks the full selection before unlinking managed worktrees.

[Activity probes](idle_activity.go) use the bound Runner stream through the pool Gateway. A Worker reports running or queued prompts, pending permissions, session writes and unacknowledged replies as Chat work. A separate interaction signal covers built-in terminals and unexpired desktop input control. Transport heartbeats and idle subscribers produce neither signal. A native snapshot can preserve a detached job. File release requires that job to finish. A failed or unrecognized reply leaves activity unknown and blocks release.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `audit`
- `conversation`
- `projects`
- `sandbox`
- `tokenledger`
<!-- END GENERATED: allowed dependencies -->

## Invariants

[Delivery checks](acp/turn_delivery.go) use the original operation, Chat, Worker generation and numbered completion. The active owner checks its claim before each ACK. A receipt-only observation can return a prior release or request the same ACK again. It carries no prompt or provider credentials.

A shared guest is provisioned without provider credentials. Turns, cancellation, model settings and event recovery target the selected chat. The gateway rejects unbound requests in project mode. The [turn grant](acp/platform.go) travels only to the Runner, in the first start headers or in a private frame on a negotiated WebSocket. Agent files, preparation and observation requests omit it. The signed preparation body includes public schemas for discovery before the first prompt. For a compatible Codex or Cursor session the Worker routes native tool callbacks over a private socket scoped to one prompt. Other sessions use `grasp-runner mcp --stdio`. The two transports cannot share a grant. The Runner associates each incoming request with the issuing Worker and running operation before forwarding it. A late reply cannot be delivered under another turn.

Setup checks the entire ignored file selection against the 32 MiB limit before creating any destination. Each retry counts existing copies and preserves local edits. Removal uses the same limit and compares each copy with its source.

Only a linked worktree with matching repository metadata and a managed receipt can be removed. The client refuses unexpected files, local edits and ignored files outside regenerable cache directories and byte-identical copies listed in `.worktreeinclude`. It never forces Git removal or deletes a branch.

Reviewed merges prepare changed paths in a private checkout. The gateway moves affected originals aside, checks for open writers and compares them to the reviewed tree before publishing files with exclusive links. If another writer has recreated a path, the original remains under `grasp-merge-*` in the worktree's Git directory. The target branch stays at its reviewed commit on failure. Conflicts use the destination marker style. Their index, merge metadata and conflict tree come from a single private Git merge.

A [file stop](file_stop.go) requires a single-use Gateway ticket. Preparation supersedes older confirmations. A running guest needs separate mounts for `/root/workspace` and `/root/source` without nested mounts. The [mount guard](workspace_mount.py) seals both before checking the final archive stamp. Only the matching archive key may undo the transition. A missing preparation endpoint cannot fall back to destructive Stop.

## In-process state

Connection clients and archive operations reuse their current gateway configuration.

[Chat preparation](project_chat.go) refreshes the signed configuration on every turn. A matching launch, Chat and Worker generation may keep the negotiated Turn WebSocket after a confirmed release. A [readiness check](acp/turn_probe.go) sends a Ping with a fresh ID over that idle socket. A matching Pong establishes reachability only. A timeout retires the socket from reuse. Only a released socket for the same endpoint, password, launch and Chat can supply the bridge session cookie for the next signed binding. An HTTP 401 on that binding triggers a new login and a fresh connection. Each [new operation](acp/turn_control.go) has its own ID, epoch and grant. An uncertain dispatch can only be observed by its original ID.

## Tests

Run `go test ./plugins/sandbox/gateway/...` from the repository root. [TestProjectChatNative](project_chat_integration_test.go) exercises two native CLIs against a deterministic local model when `GRASP_PROJECT_E2E=1`. The [platform transport tests](platform_stdio_test.go) exercise the packaged Runner, two concurrent chats, controller takeover, cancellation and Worker reuse. The Codex CLI and Cursor SDK fixture cases check process identity, native session continuity and grant rotation across ten turns and after Worker replacement. Set `GRASP_RUNTIME_BUNDLE` to an existing local runtime archive to reuse a build. Run `TestPlatformNativeHistory` with `GRASP_PROJECT_E2E=1`, Node and DeepSeek Harness installed to check native invocation and history delivery against the local model.
