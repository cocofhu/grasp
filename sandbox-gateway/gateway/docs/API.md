# Sandbox Gateway API

The gateway exposes two current APIs with distinct responsibilities.

- `/api/v1` is the control plane for sandbox creation, lifecycle, inventory,
  logs and endpoint management.
- `/api/v2` provides transport discovery and authenticated TCP connections to
  ports on a named sandbox.

Clients select direct connectivity or the gateway TCP transport in their
configuration. A failed v2 connection never triggers a direct connection or
a retry through v1.

**Public ports** include the session bridge (`8765`), code-server (`8744`),
SSH (`22`) and application ports. Direct clients use the returned host or
LoadBalancer addresses. Each service authenticates clients independently.

**Internal-only** (container network / ClusterIP, **not** published to host or
external LB): Chromium CDP (`9222`) and noVNC/websockify (`6080`). These have
**no application-layer auth**. Grasp dials them in-cluster for Pick/navigate
and VNC WS proxy. Users must **not** reach them directly — use Grasp
`/sandbox-vnc/:sandboxId/ws`, one desktop per sandbox
(Session required when platform Auth is injected). Grasp running outside
the cluster or Docker network uses the optional v2 transport below for CDP/VNC.

Docker fixes published ports when it creates a container. Kubernetes
reconciles LoadBalancer services at startup, start and reinstall to keep
CDP and noVNC on the internal network.

A gateway instance runs one driver, selected from `docker`, `kubernetes` and
`e2b`. The selected driver determines endpoints and resource limits.
When `auth.apiKeys` is configured, control-plane requests to `/api/v1`
require `Authorization: Bearer <apiKey>`. The session bridge speaks
[WSP/1](../../sandbox/docs/PROTOCOL.md).

## Authenticated TCP transport (v2)

These routes always require a configured API key. An empty or blank
`auth.apiKeys` list makes v2 requests return `503`.

```
GET /api/v2/info
Authorization: Bearer <gateway-key>
```

Example discovery response:

```json
{
  "version": 2,
  "driver": "docker",
  "transport": "grasp-tcp-v1",
  "ports": {"session": 8765, "ide": 8744, "ssh": 22, "cdp": 9222, "novnc": 6080},
  "profiles": {"universal": {"image": "universal-sandbox:local"}},
  "capabilities": {"stopMode": "cold", "diskMode": "unlimited"}
}
```

`stopMode` is `cold` for Docker/Kubernetes and `pause` for E2B. `diskMode` is
`unlimited` for Docker (no gateway-enforced quota), `pvc` for Kubernetes and
`template-minimum-free` for E2B. Grasp saves file archives before cold release; E2B pause uses the standard provider memory-snapshot contract.

```
GET /api/v2/sandboxes/{nativeSandboxID}/connect/{guestPort}
Authorization: Bearer <gateway-key>
Upgrade: websocket
Sec-WebSocket-Protocol: grasp-tcp-v1
```

The authenticated server sends only the gateway-native sandbox ID and an
integer guest port (1–65535). The service verifies its record, checks the live
driver state and resolves current driver endpoints. Unknown sandboxes/ports
return `404`; unavailable provider endpoints return `502` before upgrade.
There is no arbitrary host/URL parameter. Query strings and browser `Origin`
headers are rejected. A missing/wrong subprotocol returns `400`.

After upgrade, binary WebSocket messages carry ordered TCP bytes. Each message
must be no larger than 64 KiB; gateway messages are at most 32 KiB. Text `eof` means TCP
`CloseWrite`; the opposite direction continues until its own EOF, preserving
output after stdin closes. Other text/data after EOF violates the protocol.
Ping/Pong keeps long-lived channels alive; close or cancellation tears down
both streams. TLS termination/reverse proxies must support WebSocket upgrades
and long-lived connections. No application-specific exec/files endpoints or
browser tokens are introduced.

Grasp adapts this transport to process-local loopback listeners shared by its
existing SSH/HTTP/WS clients. They are recreated after restart, never used as
stable persisted addresses. Browser users continue through Grasp session/IDE/
terminal/preview routes; gateway keys never enter browser URLs or cookies.

## Environment profiles

Gateway YAML `docker.profiles.<name>.image` or `kubernetes.profiles.<name>.image` optionally maps a stable environment name
to a provider image identity. `POST /api/v1/sandboxes` accepts `"profile":
"universal"` instead of an image. The resolved image is returned in the usual
sandbox DTO. Unknown/empty profiles and an explicitly conflicting image
return `400`. With no profile or image, the selected backend supplies its default.

E2B advertises each key under `e2b.templates` as a profile automatically.
Omitted resources come from that selected template; explicit resources must
match its CPU/memory/minimum-free-space specification exactly. Docker/Kubernetes use the mapped
OCI image and existing resource policy. `provider`/`AGENT_PROVIDER` continue
selecting the Agent CLI independently of the environment profile.

## Health

```
GET /healthz  ->  200 {"status":"ok","driver":"docker"}
```

No auth. Useful for readiness/liveness checks.

## Create a sandbox

```
POST /api/v1/sandboxes
Content-Type: application/json
Authorization: Bearer <key>
```

Body (all fields optional):

```json
{
  "image": "universal-sandbox:local",
  "provider": "gemini",
  "env": {
    "AGENT_PROVIDER": "cursor",
    "GIT_REPOS": "app|https://github.com/acme/app|main",
    "ROOT_PASSWORD": "toor",
    "ACP_BRIDGE_PASSWORD": "s3cret"
  },
  "labels": {"owner": "team-a"},
  "workspaceDir": "/root/workspace",
  "ports": [3000, 5173],
  "mounts": ["/host/cache:/root/.cache:rw"],
  "resources": {
    "cpuCores": 2,
    "memoryMB": 4096,
    "diskGi": 160
  },
  "config": {
    "configRoot": "/root/.cursor",
    "hostPath": "/host/agent-config",
    "bundleUrl": "https://.../config.tar.gz",
    "headers": "Authorization: Bearer <token>"
  }
}
```

- `provider` selects the agent CLI (e.g. `cursor`, `claude_code`, `codebuddy`).
  The published image is one `universal-sandbox`; the gateway injects
  `AGENT_PROVIDER` when not already set.
- `env` is the injection channel to the image (see the sandbox README for the
  full variable reference: `WORKSPACE_DIR`, `GIT_REPOS`, `AGENT_PROVIDER`,
  `PREVIEW_DIRECT`, `ROOT_PASSWORD`, `SSH_KEY`, etc.).
- The gateway resolves the workspace once at creation. It takes the first
  nonempty path from `workspaceDir`, `env.WORKSPACE_DIR` and the default
  `/root/workspace`. The path must be absolute and below the filesystem root.
  The gateway rejects `.` and `..` components and NUL bytes with `400`.
  It removes repeated and trailing slashes before provisioning and saving
  the path. An explicit `workspaceDir` takes precedence over the environment.
- `ports` adds application ports on top of the gateway `ports` configuration.
- `resources` sets per-sandbox limits (same knobs as remote-dev UI):
  - `cpuCores` — CPU limit in cores (maps to k8s `limits.cpu` / docker `--cpus`)
  - `memoryMB` — memory limit in MiB (k8s `limits.memory` / docker `--memory`)
  - `diskGi` — data PVC size in GiB (kubernetes only; docker ignores)
  - omit or `0` → selected backend `resources.default`, or the selected E2B template
  - Docker/K8s values above backend `resources.max.cpuCores/memoryMB/diskGi` → `400`; E2B mismatches → `400`
- `config` seeds rules/skills/mcp before services start. Use `hostPath` for the
  Docker driver (same-host bind-mount) or `bundleUrl` (+ optional `headers`)
  which is translated to the image's `SANDBOX_INJECT` contract.
- `mounts` is docker-only.

Response `202 Accepted` as soon as the control-plane record is persisted.
Driver provisioning (k8s Namespace/Secret/PVC/Deployment/LB, or `docker run`)
and session readiness finalize run in the background — poll `GET /sandboxes/:id`
until `status` is `running` or `error`. Do not treat a slow PVC/LB as an HTTP
timeout on this POST.

`config.hostPath` is **docker-only** (same-host bind-mount). Against a remote
kubernetes gateway it is ignored; use `config.bundleUrl` (+ optional `headers`)
so the image pulls the seed archive via `SANDBOX_INJECT`.

Response body (initial `status` is usually `creating`):

```json
{
  "id": "a1b2c3d4e5f6",
  "name": "sbx-a1b2c3d4e5f6",
  "status": "creating",
  "image": "universal-sandbox:local",
  "workspaceDir": "/root/workspace",
  "envKeys": ["ACP_BRIDGE_PASSWORD", "AGENT_PROVIDER", "GIT_REPOS", "ROOT_PASSWORD", "SANDBOX_INJECT", "SANDBOX_INJECT_HEADERS"],
  "resources": {"cpuCores": 2, "memoryMB": 4096, "diskGi": 160},
  "endpoints": {}
}
```

The gateway backfills `endpoints` and flips `status` to `running` once the
sandbox is reachable (LB IP assigned where applicable, session port accepting
connections). Poll `GET /sandboxes/:id` until `status == "running"`.

## List sandboxes

```
GET /api/v1/sandboxes
GET /api/v1/sandboxes?label=owner:team-a
GET /api/v1/sandboxes?label=owner:team-a&label=env:prod
```

Returns `{"sandboxes":[ {sandbox}, ... ]}` newest first.

- Optional repeated `label=key:value` filters; all must match (AND) against the
  sandbox `labels` map written at create time.
- Value may contain `:` (only the first `:` separates key from value).
- Invalid `label` (missing `:` or empty key) → `400`.

## Get a sandbox

```
GET /api/v1/sandboxes/:id
```

```json
{
  "id": "a1b2c3d4e5f6",
  "name": "sbx-a1b2c3d4e5f6",
  "status": "running",
  "image": "universal-sandbox:local",
  "workspaceDir": "/root/workspace",
  "envKeys": ["ACP_BRIDGE_PASSWORD", "AGENT_PROVIDER", "GIT_REPOS", "ROOT_PASSWORD", "SANDBOX_INJECT", "SANDBOX_INJECT_HEADERS"],
  "resources": {"cpuCores": 2, "memoryMB": 4096, "diskGi": 160},
  "endpoints": {
    "session": "10.0.0.21:8765",
    "ide": "10.0.0.21:8744",
    "ssh": "10.0.0.21:22",
    "cdp": "10.88.0.12:9222",
    "novnc": "10.88.0.12:6080",
    "8765": "10.0.0.21:8765",
    "8744": "10.0.0.21:8744",
    "22": "10.0.0.21:22"
  }
}
```

`endpoints` carries friendly names and raw port keys. `session`/`ide`/`ssh`
(and app ports) are **public** host or LB addresses. `cdp`/`novnc` are
**internal** container IP or ClusterIP DNS (`<svc>.<ns>.svc.cluster.local`)
for in-cluster Grasp only — not user-facing, not an external LB IP.

Grasp's user `GetView` whitelist returns only `session`/`ide`/`ssh`.

Create, Get and List return the saved `workspaceDir` and a sorted list of
environment variable names in `envKeys`. Values, credentials and injection
grants stay private. Changes to deployment defaults leave this path intact.

The gateway requires the saved workload specification, environment and
labels to be readable. Get and List return `500` if a requested record has
invalid recovery data. Start, Stop, Reinstall and port publication validate
the saved inputs before changing the workload. The gateway never recreates
missing inputs from current defaults or container inspection. Explicit
deletion remains available.

Start and Reinstall check the saved resource limits against the current
policy. A saved zero means unlimited. Docker permits this when the configured
default for that resource is zero. Its maximum still applies to explicit
requests. If both the default and maximum are positive, the gateway rejects
a saved unlimited allocation before changing the workload. New creation
defaults never replace saved limits.

## Lifecycle

```
POST   /api/v1/sandboxes/:id/start      # recreate saved workload / resume E2B
POST   /api/v1/sandboxes/:id/stop       # release Docker/K8s resources / E2B memory snapshot
POST   /api/v1/sandboxes/:id/reinstall  # rebuild Pod; optional PVC wipe
DELETE /api/v1/sandboxes/:id            # remove sandbox + record
GET    /api/v1/sandboxes/:id/status     # {"status":"running|stopped|not_found|..."}
```

### Start with current configuration

Start accepts an optional JSON body, limited to 256 KiB:

```json
{
  "runtimeUrl": "https://grasp.example/runtime/bundle.tgz",
  "runtimeHeaders": "Authorization: Bearer <fresh-grant>",
  "replaceEnvKeys": ["OLD_TOOL_TOKEN", "AGENT_PROVIDER", "SANDBOX_INJECT", "SANDBOX_INJECT_HEADERS"],
  "restoreEnv": {
    "AGENT_PROVIDER": "codex",
    "SANDBOX_INJECT": "https://grasp.example/config/fresh.tgz|/root/.codex",
    "SANDBOX_INJECT_HEADERS": "Authorization: Bearer <fresh-grant>"
  }
}
```

For a released Docker/Kubernetes workload, the gateway removes `replaceEnvKeys`
from its saved environment and overlays `restoreEnv`. This refreshes config,
git, MCP, runtime and tool inputs from the control plane, including removal of
custom variables deleted since the previous run. The caller uses `envKeys` to
identify obsolete keys while retaining the existing SSH grant and workspace
path. `restoreEnv.WORKSPACE_DIR`, if supplied, must match the saved path.

The environment update and accepted creation intent are saved together before
the new workload starts. The original image, resources, ports, mounts and host
config bindings remain unchanged. Old URL-based `config` injection is cleared
when fresh inputs are supplied so expired grants cannot overwrite the new
injection. Values in `restoreEnv` take precedence over runtime URL and header settings. E2B snapshot
resume and other retained workloads ignore this cold recreation patch.

The response is `200 {"status":"starting"}`. Poll the sandbox until `running`
or `error`; for cold recreation, Grasp must restore the saved files before
admitting user work. An empty body reuses the saved inputs.

### Reinstall

```
POST /api/v1/sandboxes/:id/reinstall
Content-Type: application/json
Authorization: Bearer <key>

{"preserveData": true}
```

Reinstall uses the saved ports, mounts and workspace. It ignores endpoint
addresses cached from earlier runs. The request must contain one JSON object
with exactly one boolean field, `preserveData`. An empty or invalid body,
a duplicate key or an extra field returns `400 Bad Request` before any
workload or volume is changed.

| `preserveData` | Workload storage |
|----------------|------------------|
| `true` | Rebuild the container while retaining the PVC or Docker volume. |
| `false` | Delete the volume and rebuild with empty storage. |

Host configuration mounts remain intact. On `202 Accepted`, poll
`GET /api/v1/sandboxes/:id` until `running` or `error`.

## Single-port lookup

```
GET /api/v1/sandboxes/:id/hosts/:port  ->  {"port":8744,"address":"10.0.0.21:8744"}
```

## Status values

| status     | meaning                                                    |
|------------|------------------------------------------------------------|
| `creating` | record persisted, resource provisioning / not yet ready    |
| `running`  | ready; `endpoints` populated                               |
| `stopped`  | recoverable metadata retained; workload released or paused |
| `stopping` | save/release accepted; completion still unconfirmed         |
| `deleting` | deletion pending; durable cleanup intent retained           |
| `error`    | provisioning or reconcile failed (see `error` field)       |

## Container logs (read-only)

```
GET /api/v1/sandboxes/:id/logs
GET /api/v1/sandboxes/:id/logs?tail=5000
```

Returns the sandbox PID1 combined stdout/stderr as a synchronous JSON body
(non-follow). Used for infrastructure / boot troubleshooting — not a substitute
for the agent execution event log.

```json
{"content": "[boot] sandbox container started\n…"}
```

| Query | Default | Notes |
|-------|---------|-------|
| `tail` | `5000` | Lines from the end of the log stream |

- **Docker driver**: `docker logs --tail` (combined stdout+stderr).
- **Kubernetes driver**: client-go `Pods.GetLogs` on the sandbox pod's
  `sandbox` container (combined stdout+stderr, non-follow). Pods are located by
  labels `sandbox-gateway.io/id` and `app.kubernetes.io/managed-by=grasp-gateway-<installation-id>`;
  when multiple pods match, prefer `Running`, else the newest by creation time.
- Missing sandbox (store / no matching workload) → `404` or driver not-found
  mapped by handlers. Driver / API / CLI failure → `500` with `error`.
- Drivers that do not implement Logs still return `501`
  (`sandbox logs not supported by this driver`).
- **Required RBAC (shipped)**: the gateway ServiceAccount needs `get` on
  `pods/log` in the sandbox namespace. Incremental manifests are provided at
  `sandbox-gateway/deploy/k8s/` (`role-pods-log.yaml` +
  `rolebinding-pods-log.yaml`); apply them alongside existing Roles (do not
  replace a full production Role). Missing permission surfaces as a non-2xx
  error (not empty success).

## Last container exit (read-only)

```
GET /api/v1/sandboxes/:id/exit
```

Why the sandbox's main container last stopped, so callers can tell an OOM kill
from a network drop. `exit` is `null` when it has never exited (or the driver
cannot tell).

```json
{"exit": {"reason": "OOMKilled", "exitCode": 137, "oomKilled": true,
          "restarts": 1, "memoryMB": 8192, "at": "2026-10-07T22:31:04Z"}}
```

- `reason`: `OOMKilled` | `Error` | `Evicted` | `Completed` | `Exited` (kubelet's
  reason verbatim on Kubernetes).
- **Docker driver**: `docker inspect` `State.OOMKilled` / `ExitCode` /
  `FinishedAt`, `RestartCount`, `HostConfig.Memory`.
- **Kubernetes driver**: latest of the `sandbox` container's `state.terminated`
  / `lastState.terminated` across the sandbox's pods, or an evicted pod. Needs
  `list` on `pods` (already required by logs).

## What the gateway does NOT do

- No `exec` / file / terminal endpoints. Run commands and move files by
  connecting directly to the sandbox **SSH (`22`)** or the WSP/1 session.
- No reverse proxy for code-server, session, SSH, or app ports. Clients connect
  to the returned **public** endpoint addresses directly.
- CDP / noVNC are not an external data-plane. Users go through Grasp VNC
  WebSocket proxies; the gateway does not terminate those WS paths.
- No streaming / follow logs (`?follow=1` / SSE). Clients re-fetch on demand.
- No previous-container / multi-container log fan-out (single `sandbox` container).
- code-flow's former `/api/changes` is gone from the image; compute "changes"
  by running `git` over a direct SSH/exec connection.

### Saved environment lifecycle

`POST /sandboxes/:id/stop` accepts `{"backupKeep": 1}` (positive integer,
empty body defaults to 1). Grasp supplies `sandbox_backup.keep`. Before calling
Stop on Docker or Kubernetes, the client must commit and verify its workspace
archive: Stop deletes the container or Deployment/Pods/PVC and exclusive
services/secrets. The gateway retains the sandbox record and original creation
specification; Start recreates the workload under the same gateway ID. Returned
ports may change. The client restores its archive before admitting user work.
Docker host bind mounts are not removed. Kubernetes PV physical reclamation
continues to follow the storage class / CSI policy.

E2B Stop uses official APIs. With `backupKeep: 1`, it sends
`{"memory": true, "requireHealthyGuest": true}` to `/sandboxes/{providerID}/pause`
and resumes the same provider ID through `connect`. Larger counts create a
named memory snapshot through `/sandboxes/{providerID}/snapshots`, persist that
exact recovery point, then delete the source guest to release compute. There is
no second native pause with a later state. The newest N independent snapshots
are retained and older ones are deleted through `/templates/{immutableID}`.
A retired checkpoint still used as a native-paused clone's base remains a
structural dependency with a deletion tombstone. It does not block wake;
cancellation removes the guest first and retries deletion of that base.

Start prefers the original paused guest. Only a confirmed 404 permits recovery
from the independent checkpoint committed by the latest save; it does not select
an older checkpoint or an empty template. A replacement provider ID receives
fresh traffic/envd credentials while retaining the gateway ID and local port
bindings. Capture names, immutable IDs and pending operations survive gateway
restarts. Ambiguous creates are reconciled before any retry; unresolved outcomes
remain visible as pending work.

DELETE retains a persistent `deleting` intent until the standard guest deletion
and all gateway-owned snapshot deletions succeed. Provider lookup failures do
not establish absence. Compute quota can be released after confirmed pause or
absence while snapshot cleanup remains pending. These are API-level resource
observations, not physical process-exit or disk-GC receipts. Shared layers and
storage reclamation are provider responsibilities. Neither `snapshotKeep` nor
`snapshot-status` extensions are required.
