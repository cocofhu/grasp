---
title: Grasp architecture
navTitle: Architecture
description: How the browser, Grasp server, Runner and project Runtime communicate.
section: start
order: 40
keywords: [architecture, control plane, sandbox-gateway, sandbox, WSP, ACP, MCP, runtime bundle, network]
---

The **Grasp server** serves the interface, orchestrates work and stores data. **Runner** manages sandbox resources. The **Runtime** in each sandbox connects to Grasp to carry chat, IDE, application preview and desktop traffic. See [Module architecture](/en/guide/modules/) for package responsibilities.


## Components {#components}

| Component | Source | Responsibility |
| --- | --- | --- |
| Web interface | `web/` | Vue 3 project and conversation views. The release image serves it from the Grasp server on the same `8080` port as the API |
| Runner | `sandbox-gateway/gateway/` | Creates, stops, restores and removes sandboxes using one driver per pool |
| Sandbox image | `sandbox-gateway/sandbox/` | Environment only: system packages, agent CLIs, toolchains, code-server, sshd, the preview stack and the `grasp-bootstrap.sh` launcher |
| Runtime bundle | `sandbox-gateway/sandbox/` | The server delivers startup scripts, the agent bridge and the services that connect the project to Grasp |

## Control plane {#control-plane}

Projects own workspaces, checkouts and setup status for each repository. Conversations record their messages and, for a handoff, the source conversation ID. The sandbox service allocates compute per project, then binds each chat’s coding tool, directory, credentials and MCP token.

## One Agent turn {#turn}

1. Check ownership of the project and workspace and look up the request ID.
2. Save the message and receipt together. Process the queue in order while other conversations run independently.
3. Deliver input over the chat connection. Check the token and grants on every MCP call.
4. Record replies and usage in each conversation. An authorized `agent_handoff` opens a separate chat and queues only the explicit task. The caller receives a queue acknowledgment without waiting for or forwarding the recipient’s reply.

## Network and connection direction {#network}

Server calls each private Gateway over HTTP(S). Forward WebSocket upgrades at `/_grasp/runtime` to Server with authorization and identity headers. The project must also reach `server.mcp_advertise` for bundles and tools.

## Resource pools {#gateways}

Build Server, Gateway and the Runtime bundle from one revision. In `sandbox.runners`, give each pool a unique `id`, an HTTP(S) origin in `control_url` and a separate credential via `api_key_env`. HTTPS verifies the host against system roots or the private PEM bundle in that pool’s `ca_file`. Set `sandbox.default_runner` for multiple pools. It applies only to new allocations without an explicit pool. Existing projects retain their binding.

On Runner, set the private HTTP listener in `SBGW_CONTROL_ADDR`, the pool ID in `GRASP_RUNNER_ID`, the same secret as `SBGW_API_KEYS` and a reachable HTTPS origin as `GRASP_RUNNER_SERVERS`. The projects need access to this origin. Use one random secret of at least 32 bytes per pool. Start with dedicated storage.

Server starts reconciliation when any configured Runner answers the capability probe. An offline pool reports unknown live status. The other pools keep serving their projects. If the default pool is offline, restore it before retrying a new allocation. An unconfirmed allocation keeps its quota until the responsible pool is known or every pool has returned a full inventory.

## Image and runtime bundle {#runtime-bundle}

The image holds only the environment. Grasp's logic ships in the runtime bundle, released with the Grasp server:

- **New sandboxes** download the bundle from `GRASP_RUNTIME_URL` at creation. Without that URL the container exits, so the image cannot run without Grasp.
- **Running sandboxes** keep their installed Runtime. Create a sandbox or perform a cold recreation to load a new bundle. Resuming an E2B snapshot may restore the previous version.
- **Compatibility** is tracked by the image capability level `IMAGE_LEVEL`. The bundle declares the minimum level it needs; an older image fails to start and asks for a rebuild.

Build Server, Runner and the bundle from the same revision. Update the image when the system packages, Agent CLIs, toolchain, code-server, sshd or bootstrap script change.

## Where data lives {#data}

| Data | Location |
| --- | --- |
| Deployment secrets | Injected master key and SSH private keys |
| Messages, attachments, artifacts and workspace changes | S3 |
| Sandbox restore points | S3 archives or E2B platform snapshots |
| Agent profiles, shared settings and Git history | S3 snapshots with a current revision in SQL |
| Sandbox records and creation specs | Runner’s own database, `grasp_gateway` in the Docker example |
| Workspace files and uncommitted changes | Inside the sandbox; archived or snapshotted on stop |

Back up the database, S3 objects and keys at the same recovery point. See [Storage and backups](/en/help/storage/).

## Security boundaries {#security}

- Credentials are stored encrypted in the Grasp database and injected into sandboxes only when needed. Each repository can use its own Git credential.
- Sandbox services authenticate separately: the session endpoint has a password, and code-server and SSH use the sandbox password or key. When you open the IDE, the Grasp proxy signs in to code-server for you, so the browser never sees the sandbox password.
- Artifact MCP tokens are scoped per run, and preview page operations are routed only to the user who started that turn.
- The platform holds root access to sandboxes. The SSH gateway terminates and re-establishes connections, so its security boundary matches the platform's.
- A preview link is itself an access credential. Check who can see the content before sharing it.
