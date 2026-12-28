# Gateway control protocol

Each replica requires a private HTTP listener in `SBGW_CONTROL_ADDR`. Configure
its pool's `sandbox.pools[].control_url` on Grasp Server with the corresponding
origin or an HTTPS service in front of it. Each pool has its own bearer
credential. A private HTTPS service can use a pool-specific `ca_file`.
For Docker use a single Gateway on loopback.

## Project services

Only the pool registration listener accepts `GET /runner` over WSS.
A Runner presents its allocation bearer credential and the `Grasp-Pool`,
`Grasp-Instance` and `Grasp-Generation` headers. The Gateway checks the
signed credential against its current running allocation and launch.
A bootstrap ticket cannot register a Runner. The control response contains
`runnerOnline` and the public launch identifier `runtimeBinding`.

Server uses its pool credential for one HTTP/1.1
`POST /api/v1/sandboxes/:id/stream` per service connection.
Preserve `Connection: Upgrade`, `Upgrade: grasp-service`, `Grasp-Binding`,
`Grasp-Operation`, `Grasp-Service` and `Grasp-Port` on any private proxy.
The [service numbers](../../link/service.go) select a fixed set of targets.
Only Application accepts a nonzero port, which must be a validated,
registered loopback port. All other targets require port zero.

| Grasp-Service | Target | Use |
| --- | --- | --- |
| 1 | Session | Shared project API. The Runner rejects turn start and observe requests here. |
| 2 | IDE | Editor sign-in, HTTP and WebSocket traffic. |
| 3 | SSH | SSH access and internal probes without reserving an interactive terminal. |
| 4 | Browser | Chromium CDP discovery and WebSocket connections. |
| 5 | Desktop | Desktop display and audio streams. |
| 6 | Activity | One byte reporting activity for suspension decisions. |
| 7 | Application | Preview probes, HTTP and WebSocket traffic to a registered application. |
| 8 | Turn | One WebSocket upgrade for `GET /api/turn/start` or `GET /api/turn/observe`. The query operation must match the stream operation. |
| 9 | Terminal | Interactive shell over SSH. The Runner reserves a terminal before acknowledging the open. An open terminal prevents idle suspension. |

Server assigns a fresh operation ID to ordinary opens. Turn uses the
[stable operation ID](../../link/turn.go) derived from the committed user
message ID, including when observing that turn after a reconnect.
The Gateway checks the running allocation and resolves the
pool, instance and binding in Redis. A local holder opens the stream directly.

A remote open uses one authenticated
`POST /api/v1/sandboxes/:id/stream/forward` to the configured holder.
It carries the same operation and service, plus `Grasp-Pool`, `Grasp-Owner`
and `Grasp-Connection`. Only this terminal route accepts the three extra
headers. It checks the current launch, process, Redis lease and local
connection. The Runner WSS subprotocol is `grasp-stream-v2`. The service
packet carries one service byte, a big-endian two-byte port, two one-byte
lengths, then the operation ID and expected connection ID in ASCII.

Only a positive Runner acknowledgement permits 101. Offline ingress returns
503. A pre-dispatch mismatch returns 409 with `Grasp-Result: relocate`.
A missing acknowledgement returns 502 with `Grasp-Result: unknown` when the
control socket is still available. A lost upgrade or subsequent application
reply cannot prove that the service did not start. No hop retries. See
[deployment](../../GATEWAY.md#replicated-control-plane).

On established Session and Turn streams, the holder checks ownership at
each mutating HTTP request header and WebSocket upgrade. After the upgrade it checks
before forwarding the bytes that complete each client data message.
Fragmentation and relay buffer sizes do not affect the number of checks.
HTTP body chunks, read-only GET and HEAD requests, WebSocket control
frames, responses and bulk services incur no extra route lookups.
The holder forwards the original bytes. An expired or replaced lease, or
a failed lookup, stops command delivery on that stream. After 101 there is
no relocation response or automatic retry. A running Worker can still be
observed using the original turn operation ID.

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

On the private control listener, `GET /healthz` returns 200 with `status: ok`
and the `driver` used for recovery. `GET /readyz` returns 200 when the pool
and its dependencies are ready, or 503 when unavailable. The two-second
readiness check includes PostgreSQL for every driver. A database outage
leaves liveness and driver discovery available. Both probes work without
credentials. Server uses authenticated `GET /api/v1/capabilities`
to verify the pool and selected profile.

The first SIGTERM or SIGINT makes readiness, new control operations and
new downloads return 503. Only the control listener serves probes. Liveness
stays available on fresh connections while either port has requests in
flight. Both listeners close when those requests finish or after a shared
10-second deadline. The Gateway then cancels unfinished requests and closes
their connections. Additional signals do not restart the timer.

## Create a sandbox

```
POST /api/v1/sandboxes
Content-Type: application/json
Authorization: Bearer <key>
```

The default sandbox image and all E2B templates require a full `bootstrap`
batch. Omitting it returns `400` before provisioning. Normally Grasp Server
publishes the inputs and submits this request. For a private control client,
set `PRIVATE_B5_BATCH` to a protected file containing that exact, unexpired
JSON batch object for this owner. It must reference objects already committed
by Server. Keep both the file and the pool credential out of the guest.

```bash
set -eo pipefail
jq -ce --arg pool "$POOL_ID" '
  {provider: "codex", workspaceDir: "/root/workspace",
   labels: {"grasp.gateway.id": $pool}, bootstrap: .}
' "$PRIVATE_B5_BATCH" |
  curl --fail-with-body -H "Authorization: Bearer $POOL_KEY" \
    -H 'Content-Type: application/json' --data-binary @- \
    "$CONTROL_URL/api/v1/sandboxes"
```

- `provider` selects the agent CLI (e.g. `cursor`, `claude_code`, `codebuddy`).
  The published image is one `universal-sandbox`; the gateway injects
  `AGENT_PROVIDER` when not already set.
- `env` is the injection channel to the image (see the sandbox README for the
  full variable reference: `WORKSPACE_DIR`, `GIT_REPOS`, `AGENT_PROVIDER`,
  `ROOT_PASSWORD`, `SSH_KEY`, etc.).
- The gateway resolves the workspace once at creation. It takes the first
  nonempty path from `workspaceDir`, `env.WORKSPACE_DIR` and the default
  `/root/workspace`. The path must be absolute and below the filesystem root.
  The gateway rejects `.` and `..` components and NUL bytes with `400`.
  It removes repeated and trailing slashes before provisioning and saving
  the path. An explicit `workspaceDir` takes precedence over the environment.
- `resources` sets per-sandbox limits (same knobs as remote-dev UI):
  - `cpuCores` — CPU limit in cores (maps to k8s `limits.cpu` / docker `--cpus`)
  - `memoryMB` — memory limit in MiB (k8s `limits.memory` / docker `--memory`)
  - `diskGi` — data PVC size in GiB (kubernetes only; docker ignores)
  - omit or `0` → selected backend `resources.default`, or the selected E2B template
  - Docker/K8s values above backend `resources.max.cpuCores/memoryMB/diskGi` → `400`; E2B mismatches → `400`
- `config.hostPath` is an optional Docker-only host mount.
- `bootstrap` is a control-only batch. It carries `grant`, `token`, `until`
  (RFC3339) and ordered `files`. Each file pins `role`, `sha256` and `size`.
  A full batch has Git, optional config with an absolute `destination`, then
  Runtime. A retained workload receives only Runtime. The Gateway supplies
  the URL and guest ticket. These values cannot be set through `env`.
- `mounts` is docker-only.

Response `202 Accepted` as soon as the control-plane record is persisted.
Driver provisioning (k8s Namespace/Secret/PVC/Deployment, or `docker run`)
and session readiness finalize run in the background — poll `GET /sandboxes/:id`
until `status` is `running` or `error`. Do not treat a slow PVC as an HTTP
timeout on this POST.

The separate download listener accepts only GET on the ticket's exact
`/bootstrap/<id>/<full|resume>/<manifest-sha256>` and its
`/<role>/<sha256>` children. Neither listener proxies arbitrary addresses.

```json
{
  "id": "a1b2c3d4e5f6",
  "name": "sbx-a1b2c3d4e5f6",
  "status": "creating",
  "image": "universal-sandbox:local",
  "workspaceDir": "/root/workspace",
  "envKeys": ["ACP_BRIDGE_PASSWORD", "AGENT_PROVIDER", "GIT_REPOS", "ROOT_PASSWORD", "GRASP_RUNTIME_URL", "SANDBOX_INJECT_HEADERS"],
  "resources": {"cpuCores": 2, "memoryMB": 4096, "diskGi": 160},
  "runtimeBinding": "<allocation binding>"
}
```

Server waits for both provider readiness and the Runtime link. Cancellation
while waiting for admission stops the create request. Once PostgreSQL commits
the record, provisioning can continue after the client disconnects.

### Resolve a lost create response

Grasp Server assigns each attempt a new reservation name. The labels
`grasp.managed` and `grasp.name` identify the installation and reservation.
While a sandbox with this pair exists in the pool, another create with
the same pair receives `409 Conflict`, even if other labels differ. This
includes provisioning and pending deletion. Gateway keeps the original
record and does not dispatch another create. Once cleanup succeeds, Gateway
deletes the record and closes its original reservation in one transaction.
Replaying the same pair still returns `409 Conflict`. Use a new reservation
name for a replacement sandbox. A conflict alone cannot confirm closure.

After a lost response, Server checks all pools for a matching record. If
the inventory is complete and empty for this reservation, Server calls
the authenticated endpoint on every pool.

```http
POST /api/v1/reservations/close
Content-Type: application/json
Authorization: Bearer <key>

{"installation":"installation-id","name":"grasp-sb-unique-attempt"}
```

The check, create admission and final deletion use the same PostgreSQL lock.
An accepted guest returns `{"closed":false}` and remains available for
adoption on the next inventory pass. If the reservation is absent, Gateway
records its closure and returns `{"closed":true}`. Repeating the close is
safe. A delayed create with the closed pair receives `409 Conflict`.
Only explicit closure by every pool releases quota. An unavailable pool,
an older Gateway or an inconclusive response leaves the reservation pending.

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

List checks the saved launch against the Redis route before querying the
provider. The online checks share a five-second budget. If the budget
expires, the Gateway returns 503 without a partial list. Opening a stream
always verifies the allocation and the route again.

## Get a sandbox

`GET /api/v1/sandboxes/:id` returns the current allocation, including its identity,
labels, image, status, resources and Runtime binding. A running provider workload
also needs its authenticated Runtime connection before it can accept requests.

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
  "bootstrap": {
    "grant": "<owner>.<nonce>", "token": "<reader capability>", "until": "<RFC3339>",
    "files": [
      {"role": "git", "sha256": "<git digest>", "size": 120},
      {"role": "config", "destination": "/root/.codex", "sha256": "<config digest>", "size": 450},
      {"role": "runtime", "sha256": "<runtime digest>", "size": 8000000}
    ]
  },
  "runtimeBinding": "<binding observed before preparing restore inputs>",
  "replaceEnvKeys": ["OLD_TOOL_TOKEN", "AGENT_PROVIDER"],
  "restoreEnv": {"AGENT_PROVIDER": "codex"}
}
```

For a released Docker/Kubernetes workload, the gateway removes `replaceEnvKeys`
from its saved environment and overlays `restoreEnv`. This refreshes config,
git, MCP, runtime and tool inputs from the control plane, including removal of
custom variables deleted since the previous run. The caller uses `envKeys` to
identify obsolete keys while retaining the existing SSH grant and workspace
path. `restoreEnv.WORKSPACE_DIR`, if supplied, must match the saved path.

The environment update and accepted creation intent are saved together before
the new workload starts. The original image, resources, mounts and host
config bindings remain unchanged. A retained Docker container receives its
updated `bootstrapScript` and guest ticket in a root-only file. Kubernetes
uses the workload Secret. E2B snapshot resume skips the cold patch and
retires the original download ticket.

The response is `200 {"status":"starting"}`. Poll the sandbox until `running`
or `error`; for cold recreation, Grasp must restore the saved files before
admitting user work. Check `workloadReleased` on the sandbox record. An
older recovery point alone does not imply release. For a retained workload
send only Runtime and the matching `bootstrapScript`. The new ticket is
available across replicas before the driver starts the process. After a lost
reply, check the record and provider state before retrying.

### Project workspace recovery

A released project requires the observed `runtimeBinding` on Start. The
Gateway rejects stale starts or a change to the saved project role. A new
allocation receives a fresh launch. After a verified Runner registers,
Get and List return `runnerOnline: false` and an opaque `workspaceRevision`
until the workspace is ready. A revision alone cannot open a service.

Only the Server holding the exclusive database lease may send
`POST /api/v1/sandboxes/:id/workspace`. Supply the new `runtimeBinding`,
saved `workspaceDir` and exactly one of the following fields.

| Field | Effect |
| --- | --- |
| `revision` | Exchanges the observed revision for a private `writer`. The value is valid only as the SSH stream binding for recovery. A new claim invalidates the previous writer. |
| `writer` | Consumes the current writer after Server validates the root and all project spaces. Regular streams now use the new Runtime binding. |

Both calls require a confirmed live resource and return HTTP 200 with
`{"writer":"..."}`, empty on completion. A malformed request returns 400.
A changed claim, resource or launch returns 409. Recheck the database lease
and read the current sandbox before attempting a takeover. Gateway stores
only the writer digest. The connection holder checks the writer and the
current route on each write to a private SSH stream. Changing or consuming
the writer also cuts off further input on previously opened streams. Keep
the writer out of logs. New projects and same-instance reconnects require
no exchange.

### Reinstall

```
POST /api/v1/sandboxes/:id/reinstall
Content-Type: application/json
Authorization: Bearer <key>

{"preserveData": true}
```

Reinstall uses the saved mounts and workspace. It ignores endpoint
addresses cached from earlier runs. The request must contain one JSON object
with exactly one boolean field, `preserveData`. An empty or invalid body,
a duplicate key or an extra field returns `400 Bad Request` before any
workload or volume is changed.

| `preserveData` | Workload storage |
|----------------|------------------|
| `true` | Rebuild the container while retaining the PVC or Docker volume. |
| `false` | Delete the volume and rebuild with empty storage. |

The Gateway keeps the last complete batch encrypted through retained and
snapshot starts. Reinstall requires its original grants to remain valid.
The Gateway checks each object with Server before replacing the workload.
A missing, expired or revoked batch cannot authorize destruction. The original
allocation and ticket remain paired until the replacement is dispatched.

Host configuration mounts remain intact. A `202 Accepted` means the operation
ID and preparation phase are durable. Poll `GET /api/v1/sandboxes/:id` while
the status is `pulling` or `creating`. Check the `error` field even when the
status returns to `running`. If preparation fails before replacement, the
original workload keeps its status, data and Runtime binding. Its `error`
field reports the failed reinstall. Once replacement may have started,
Gateway checks the provider's generation before confirming success. A
mismatch requires an explicit retry. A transient probe failure is retried.

When Kubernetes rejects a replacement write, the sandbox detail and list
responses report `status: "error"`. The `error` field identifies the step
(`Secret`, `PersistentVolumeClaim` or `Deployment`) and can include the
provider's HTTP status and a recognized reason. For example, a Secret
update that exceeds quota reports
`replacement write rejected for Secret (HTTP 403 Forbidden, quota exceeded)`.
A validation failure can report `HTTP 422 Invalid`. Unknown reasons, provider
messages, object names and submitted values are omitted. The provider
status in this field does not change the HTTP status of the Gateway request.

## Status values

| status     | meaning                                                    |
|------------|------------------------------------------------------------|
| `pulling`  | image preparation in progress |
| `creating` | record persisted, resource provisioning / not yet ready    |
| `running`  | provider workload running                               |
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

## Runtime services

File operations and terminal commands run through the Runtime SSH stream.
Browser access to the desktop, IDE and previews is mediated by Grasp Server.

### Saved environment lifecycle

`POST /sandboxes/:id/stop` accepts `{"backupKeep": 1}` (positive integer,
empty body defaults to 1). Grasp supplies `sandbox_backup.keep`. Before calling
Stop on Docker or Kubernetes, the client must commit and verify its workspace
archive: Stop deletes the container or Deployment/Pods/PVC and exclusive
secrets. The gateway retains the sandbox record and original creation
specification; Start recreates the workload under the same gateway ID. A fresh allocation receives a new binding. The client restores its archive before admitting user work.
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
fresh traffic/envd credentials while retaining the gateway ID. Capture names, immutable IDs and pending operations survive gateway
restarts. Ambiguous creates are reconciled before any retry; unresolved outcomes
remain visible as pending work.

DELETE retains a persistent `deleting` intent until the standard guest deletion
and all gateway-owned snapshot deletions succeed. Provider lookup failures do
not establish absence. Compute quota can be released after confirmed pause or
absence while snapshot cleanup remains pending. These are API-level resource
observations, not physical process-exit or disk-GC receipts. Shared layers and
storage reclamation are provider responsibilities. Neither `snapshotKeep` nor
`snapshot-status` extensions are required.
