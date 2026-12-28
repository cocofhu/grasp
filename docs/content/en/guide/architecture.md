---
title: Grasp architecture
navTitle: Architecture
description: How the browser, Grasp server, Gateway and sandbox Runner communicate.
section: start
order: 40
keywords: [architecture, control plane, sandbox-gateway, sandbox, WSP, ACP, MCP, runtime bundle, network]
---

The **Grasp server** serves the interface, orchestrates work and stores data. **Gateway** manages sandbox resources. The **Runner** in each sandbox connects to its Gateway to carry chat, IDE, application preview and desktop traffic. See [Module architecture](/en/guide/modules/) for package responsibilities.


## Components {#components}

| Component | Source | Responsibility |
| --- | --- | --- |
| Web interface | `web/` | Vue 3 project and conversation views. The release image serves it from the Grasp server on the same `8080` port as the API |
| Gateway | `sandbox-gateway/gateway/` | Creates, stops, restores and removes sandboxes using one driver per pool |
| Sandbox image | `sandbox-gateway/sandbox/` | Environment only: system packages, agent CLIs, toolchains, code-server, sshd, the preview stack and the `grasp-bootstrap.sh` launcher |
| Runtime bundle | `sandbox-gateway/sandbox/` | Server publishes the bundle. The pool Gateway delivers startup scripts, the agent bridge and the Runner to the sandbox |

## Control plane {#control-plane}

Projects own workspaces, checkouts and setup status for each repository. Conversations record their messages and, for a handoff, the source conversation ID. The sandbox service allocates compute per project, then binds each chat’s coding tool, directory, credentials and MCP token.

## One Agent turn {#turn}

1. Check ownership of the project and workspace and look up the request ID.
2. Save the message and receipt together. Process the queue in order while other conversations run independently.
3. Deliver input over the chat connection. Check the token and grants on every MCP call.
4. Record replies and usage in each conversation. An authorized `agent_handoff` targets an existing chat or creates one by agent name. The server commits version grants, queue entry and receipt together. The caller receives a queue acknowledgment without waiting for or forwarding the recipient’s reply.

## Network and connection direction {#network}

Each Runner opens one outbound WSS connection to its pool Gateway. Server requests named service streams over the private control endpoint on port 8090. In a replicated pool, a Gateway can forward an open once to the recorded holder, which checks the current connection before dispatch.

In Docker Compose, Gateway terminates TLS on port 18443. In the Kubernetes example, the Runner registers at `wss://sandbox-gateway.grasp-system.svc:8444/runner`. The proxy in the Gateway Pod terminates TLS on port 8444 and forwards only the exact path `/runner` to `127.0.0.1:8093`, preserving the WebSocket upgrade, authorization and identity headers.

Runner registration and chat Workers have independent lifetimes. The holder rechecks ownership before delivering another command on an existing session. After a reconnect, a running Worker retains the turn and its operation ID. See [Multiple gateway replicas](/en/help/gateway/#replicas).

Sandbox startup uses a short-lived grant on Gateway port 8091. Gateway reads the published batch from Server on private port 8092.

The Runner also has a single HTTP(S) origin for platform tools, artifacts and authorized references. Server listens separately on port 8094 by default. Chat, interaction and control traffic stays on the pool Gateway. Keep the browser API and bundle reader off the Runner network. See [access settings](/en/help/security/#addresses).

## Resource pools {#gateways}

Build Server, Gateway and the Runtime bundle from one revision. In `sandbox.pools`, give each pool a unique `id`, an HTTP(S) origin in `control_url` and a separate credential via `api_key_env`. HTTPS verifies the host against system roots or the private PEM bundle in that pool’s `ca_file`. Set `sandbox.default_pool` for multiple pools. It applies only to new allocations without an explicit pool. Existing projects retain their binding.

On Gateway set `SBGW_CONTROL_ADDR`, `SBGW_POOL_ID`, a unique `SBGW_API_KEYS` secret of at least 32 bytes, `SBGW_RUNNER_ADDR` and `SBGW_RUNNER_URL=wss://pool.example.com/runner`.

Server starts reconciliation when any configured Gateway answers the capability probe. An offline pool reports unknown live status. The other pools keep serving their projects. If the default pool is offline, restore it before retrying a new allocation. An unconfirmed allocation keeps its quota until the responsible pool is known or every pool has returned a full inventory.

## Image and runtime bundle {#runtime-bundle}

The image holds only the environment. Grasp's logic ships in the runtime bundle, released with the Grasp server:

- **New sandboxes** download the bundle from `GRASP_RUNTIME_URL` at creation. Without that URL the container exits, so the image cannot run without Grasp.
- **Running sandboxes** keep their installed Runtime. Create a sandbox or perform a cold recreation to load a new bundle. Resuming an E2B snapshot may restore the previous version.
- **Compatibility** is tracked by the image capability level `IMAGE_LEVEL`. The bundle declares the minimum level it needs; an older image fails to start and asks for a rebuild.

Build Server, Gateway and the bundle from the same revision. Update the image when the system packages, Agent CLIs, toolchain, code-server, sshd or bootstrap script change.

## Where data lives {#data}

| Data | Location |
| --- | --- |
| Deployment secrets | Injected master key and SSH private keys |
| Messages, attachments, artifacts and workspace changes | S3 |
| Sandbox restore points | S3 archives or E2B platform snapshots |
| Agent profiles, shared settings and Git history | S3 snapshots with a current revision in SQL |
| Sandbox records and creation specs | Gateway’s own database, `grasp_gateway` in the Docker example |
| Workspace files and uncommitted changes | Inside the sandbox; archived or snapshotted on stop |

Back up the database, S3 objects and keys at the same recovery point. See [Storage and backups](/en/help/storage/).

## Security boundaries {#security}

- Credentials are stored encrypted in the Grasp database and injected into sandboxes only when needed. Each repository can use its own Git credential.
- Sandbox services authenticate separately: the session endpoint has a password, and code-server and SSH use the sandbox password or key. When you open the IDE, the Grasp proxy signs in to code-server for you, so the browser never sees the sandbox password.
- Artifact MCP tokens are scoped per run, and preview page operations are routed only to the user who started that turn.
- The platform holds root access to sandboxes. The SSH gateway terminates and re-establishes connections, so its security boundary matches the platform's.
- A preview link is itself an access credential. Check who can see the content before sharing it.
