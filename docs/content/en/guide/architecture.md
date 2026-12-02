---
title: Grasp architecture
navTitle: Architecture
description: What the control plane, sandbox gateway, sandboxes and browser each do, and how data moves between them.
section: start
order: 40
keywords: [architecture, control plane, sandbox-gateway, sandbox, WSP, ACP, MCP, runtime bundle, network]
---

Grasp has three layers. The **Grasp control plane** serves the interface, runs orchestration and keeps the data. **sandbox-gateway** creates and reclaims sandboxes. **Sandboxes** run the agent CLIs and the development environment. Users only reach the control plane; IDEs, previews and remote desktops are proxied through it. For a package-by-package breakdown, see [Module architecture](/en/guide/modules/).

![Grasp architecture: browsers, local IDEs and external systems connect to the Grasp control plane. The control plane manages sandboxes through one sandbox-gateway per driver and reaches sandbox services directly or through an authenticated channel. Sandboxes call back to the control plane through mcp_advertise.](/assets/help/architecture-en.svg)

## Components {#components}

| Component | Source | Responsibility |
| --- | --- | --- |
| Web interface | `web/` | Vue 3 and the Vue Flow canvas. The release image serves it from the Grasp server on the same `8080` port as the API |
| Grasp server | `server/` | Go service with the REST and WebSocket API, workflow engine, session control, Artifact MCP, browser proxies and SSH gateway |
| sandbox-gateway | `sandbox-gateway/gateway/` | Sandbox control plane. Creates, stops, starts, reinstalls and deletes sandboxes and returns their port addresses. Each deployment runs one driver |
| Sandbox image | `sandbox-gateway/sandbox/` | Environment only: system packages, agent CLIs, toolchains, code-server, sshd, the preview stack and the `grasp-bootstrap.sh` launcher |
| Runtime bundle | `scripts/`, `cmd/`, `internal/`, and `web/` under `sandbox-gateway/sandbox/` | Grasp's in-sandbox logic: `startup.sh`, the ACP bridge `backend`, preview injection, and more, served by the Grasp server |

## Inside the control plane {#control-plane}

- The **workflow engine** runs a workflow as a finite-state machine. Nodes are states and `success`, `failure` and `rollback` edges are transitions. The engine evaluates `when` guards, persists each node's execution and the run trace, and on rollback restores the checkpoint's variables with the error context. See [Workflows](/en/guide/workflows/).
- **Session control** keeps one queue of pending turns per conversation and runs them in order with a single worker. A browser disconnect never fails a turn; after reconnecting, the interface is rebuilt from the server's dialogue state. Every agent conversation uses this mechanism.
- The **agent runtime** picks the coding tool, credential and model from the agent's model group and starts that CLI in the sandbox. See [Model groups and agents](/en/help/agents-models/).
- **Artifact MCP** is the built-in `grasp-tool` server. Each run or session gets its own endpoint and token, valid only while that run is live, so one run cannot read another run's artifacts.
- **Browser proxies** forward sandbox services to signed-in users: `/sandbox/:id/` is code-server with automatic login, `/sandbox-bridge/:id/` is the agent session, `/preview/...` is the app preview and `/sandbox-vnc/:id/ws` is the sandbox desktop.
- The **SSH gateway** lets local IDEs connect to sandboxes with registered public keys. See [Local IDE](/en/help/local-ide/).
- The **external API** under `/v1` uses workflow API keys to start runs, check status, download artifacts and cancel runs. It is authenticated separately from browser sessions.

## One agent turn {#turn}

![Animation: the six steps of one agent turn: request, create a sandbox, start the environment, start the turn, call back to MCP, push results.](/assets/help/video/turn-en.mp4)

1. A user sends a Solo message, or a workflow reaches an agent node.
2. When no sandbox is available, Grasp calls the gateway's `POST /api/v1/sandboxes` with environment such as the runtime bundle URL `GRASP_RUNTIME_URL`. The gateway chooses the image or template.
3. On start, `grasp-bootstrap.sh` downloads and verifies the runtime bundle and runs `startup.sh`. It injects credentials and configuration, clones repositories, then starts `backend`, code-server, sshd and the preview stack.
4. Grasp connects to the sandbox session endpoint (WSP/1, default `8765`) and starts the turn. `backend` drives the selected CLI over ACP: long-running CLIs use JSON-RPC over stdio, others start a process per turn and resume the previous one.
5. While working, the agent calls back to Grasp's Artifact MCP through the injected `mcp.json` to submit artifacts, present interactive question cards, and register previews. It drives the sandbox browser through the `chrome-devtools` MCP.
6. Events flow back to Grasp, are persisted and pushed to the browser. Token usage is written to the ledger.
7. To show workspace changes, Grasp runs git in the sandbox over SSH. Neither the sandbox nor the gateway offers a changes endpoint.

## Network and connection direction {#network}

![Animation: in direct mode Grasp dials sandbox endpoints; in gateway mode all data goes through the gateway's authenticated v2 channel.](/assets/help/video/transport-en.mp4)

| Direction | Purpose | Notes |
| --- | --- | --- |
| Browser → Grasp | Interface, API, IDE, preview, desktop | Browsers only need `server.public_advertise` |
| Local IDE → Grasp | SSH gateway, default `2222` | The gateway connects to the sandbox sshd as root |
| Grasp → gateway | Lifecycle API `/api/v1` | Bearer key when `auth.apiKeys` is configured |
| Grasp → sandbox | SSH `22`, session `8765`, code-server `8744`, CDP `9222`, noVNC `6080` | `direct` dials the endpoints the gateway returns; `gateway` uses the gateway's authenticated v2 TCP channel |
| Sandbox → Grasp | Runtime bundle, configuration bundle, MCP, callbacks | Uses `server.mcp_advertise`, which must be reachable from inside the sandbox. The data channel does not replace it |

CDP and noVNC have no application-level authentication. They stay on the container or cluster network and are never published to the host or a load balancer; users always reach the desktop through Grasp's proxy. When the gateway runs on another network, enable the `gateway` transport so Grasp no longer needs direct access to sandbox endpoints.

## Multiple gateways and backends {#gateways}

Each sandbox-gateway deployment runs exactly one driver: `docker`, `kubernetes` or `e2b`. One Grasp can register several named connections under `sandbox.gateways`. `sandbox.default_gateway` decides which one new sandboxes use; existing sandboxes keep the connection they were created with. To support another cloud provider, implement an adapter gateway that satisfies the minimum gateway contract. See [Gateway and previews](/en/help/gateway/).

Drivers stop sandboxes differently. Docker and Kubernetes stop cold: Grasp first saves and verifies a workspace archive, then the gateway deletes the container or Pod; the next start recreates it and restores the archive. E2B pauses with a native snapshot and keeps process memory on resume. See [Sandbox lifecycle](/en/help/sandbox-lifecycle/).

## Image and runtime bundle {#runtime-bundle}

The image holds only the environment. Grasp's logic ships in the runtime bundle, released with the Grasp server:

- **New sandboxes** download the bundle from `GRASP_RUNTIME_URL` at creation. Without that URL the container exits, so the image cannot run without Grasp.
- **Running sandboxes** compare versions each time they are used. On a mismatch, Grasp pushes the new bundle over SSH and restarts `backend` once it is idle. One-time startup steps such as credentials and cloning do not rerun, so those changes only reach new sandboxes.
- **Compatibility** is tracked by the image capability level `IMAGE_LEVEL`. The bundle declares the minimum level it needs; an older image fails to start and asks for a rebuild.

As a result, the image only needs updating when system packages, agent CLIs, toolchains, code-server or sshd change. Upgrade the Grasp server first, then the sandbox image.

## Where data lives {#data}

| Data | Location |
| --- | --- |
| Workflows, runs, conversations, artifact records, sessions, encrypted credentials | Grasp database: `database.driver` supports SQLite, MySQL and PostgreSQL |
| Credential encryption master key | `security.secrets_key`. Changing it makes existing credentials undecryptable |
| Attachments and artifact files | `storage.blobs_root` |
| Workspace archives of stopped sandboxes | `solo_backup.local_dir` or the configured S3-compatible store |
| Agent configuration | `engine.profiles_root` |
| Sandbox records and creation specs | The gateway's own database, `gateway.db` in the Docker example |
| Workspace files and uncommitted changes | Inside the sandbox; archived or snapshotted on stop |

Back up the Grasp database, the encryption master key and `storage.blobs_root` together. For all settings, see [Deployment configuration](/en/help/configuration/).

## Security boundaries {#security}

- Credentials are stored encrypted in the Grasp database and injected into sandboxes only when needed. Each repository can use its own Git credential.
- Sandbox services authenticate separately: the session endpoint has a password, and code-server and SSH use the sandbox password or key. When you open the IDE, the Grasp proxy signs in to code-server for you, so the browser never sees the sandbox password.
- Artifact MCP tokens are scoped per run, and preview page operations are routed only to the user who started that turn.
- The platform holds root access to sandboxes. The SSH gateway terminates and re-establishes connections, so its security boundary matches the platform's.
- A preview link is itself an access credential. Check who can see the content before sharing it.
