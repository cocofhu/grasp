---
title: Grasp architecture
navTitle: Architecture
description: What the control plane, sandbox gateway, sandboxes and browser each do, and how data moves between them.
section: start
order: 40
keywords: [architecture, control plane, sandbox-gateway, sandbox, WSP, ACP, MCP, runtime bundle, network]
---

Grasp has three layers. The **Grasp control plane** serves the interface, runs orchestration and keeps the data. **sandbox-gateway** creates and reclaims sandboxes. **Sandboxes** run the agent CLIs and the development environment. Users only reach the control plane; IDEs, previews and remote desktops are proxied through it. For a package-by-package breakdown, see [Module architecture](/en/guide/modules/).


## Components {#components}

| Component | Source | Responsibility |
| --- | --- | --- |
| Web interface | `web/` | Vue 3 project and conversation views. The release image serves it from the Grasp server on the same `8080` port as the API |
| sandbox-gateway | `sandbox-gateway/gateway/` | Sandbox control plane. Creates, stops, starts, reinstalls and deletes sandboxes and returns their port addresses. Each deployment runs one driver |
| Sandbox image | `sandbox-gateway/sandbox/` | Environment only: system packages, agent CLIs, toolchains, code-server, sshd, the preview stack and the `grasp-bootstrap.sh` launcher |
| Runtime bundle | `scripts/`, `cmd/`, `internal/`, and `web/` under `sandbox-gateway/sandbox/` | Grasp's in-sandbox logic: `startup.sh`, the ACP bridge `backend`, preview injection, and more, served by the Grasp server |

## Control plane {#control-plane}

Projects own workspaces, checkouts and setup status for each repository. Conversations record their messages and, for a handoff, the source conversation ID. The sandbox service allocates compute per project, then binds each chat’s coding tool, directory, credentials and MCP token.

## One Agent turn {#turn}

1. Check ownership of the project and workspace and look up the request ID.
2. Save the message and receipt together. Process the queue in order while other conversations run independently.
3. Deliver input over the chat connection. Check the token and grants on every MCP call.
4. Record replies and usage in each conversation. An authorized `agent_handoff` opens a separate chat and queues only the explicit task. The caller receives a queue acknowledgment without waiting for or forwarding the recipient’s reply.

## Network and connection direction {#network}

Allow WebSocket upgrades at `/_grasp/runner` and `/_grasp/runtime` before application readiness. The first connection handles lifecycle and the second carries named project services. Preserve authorization and machine headers. The project must also reach `server.mcp_advertise` for bundles and tools.

## Resource pools {#gateways}

Build Grasp Server, Runner and the Runtime bundle from one revision. Give each pool a stable ID in `sandbox.runners` and an independent secret via `api_key_env`. The default pool is `local` using `GRASP_RUNNER_SECRET`. When there is more than one pool, set `sandbox.default_runner`. Existing allocations keep their pool.

On Runner, set `GRASP_RUNNER_ID`, the same secret as `SBGW_API_KEYS` and a reachable HTTPS origin as `GRASP_RUNNER_SERVERS`. Both Runner and the projects need access to this origin. Use one random secret of at least 32 bytes per pool. Start with dedicated storage.
## Image and runtime bundle {#runtime-bundle}

The image holds only the environment. Grasp's logic ships in the runtime bundle, released with the Grasp server:

- **New sandboxes** download the bundle from `GRASP_RUNTIME_URL` at creation. Without that URL the container exits, so the image cannot run without Grasp.
- **Running sandboxes** compare versions each time they are used. On a mismatch, Grasp pushes the new bundle over SSH and restarts `backend` once it is idle. One-time startup steps such as credentials and cloning do not rerun, so those changes only reach new sandboxes.
- **Compatibility** is tracked by the image capability level `IMAGE_LEVEL`. The bundle declares the minimum level it needs; an older image fails to start and asks for a rebuild.

As a result, the image only needs updating when system packages, agent CLIs, toolchains, code-server or sshd change. Upgrade the Grasp server first, then the sandbox image.

## Where data lives {#data}

| Data | Location |
| --- | --- |
| Credential encryption master key | `security.secrets_key`. Changing it makes existing credentials undecryptable |
| Attachments and artifact files | `storage.blobs_root` |
| Workspace archives of stopped sandboxes | `sandbox_backup.local_dir` or the configured S3-compatible store |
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
