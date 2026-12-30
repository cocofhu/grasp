# Gateway deployment

## Gateway control and Runtime connections

Server calls each pool over HTTP(S). Deploy Server,
Gateway and the Runtime bundle from the same commit. Start with separate
databases, work directories and backup storage. Keep previous installations
isolated when retaining their data.

```mermaid
flowchart LR
  user[Browser or CLI] -->|HTTPS| server[Grasp Server]
  ssh[Remote SSH client] -->|SSH| server
  server --- picker[Page Harness for HTML previews]
  server -->|HTTP or HTTPS · lifecycle and service streams| gateway[Gateway]
  gateway -->|create and release| provider[Docker, Kubernetes or E2B]
  provider --> project
  subgraph project[Project sandbox]
    runtime[Runner] ---|Unix socket| api[Chat API and workers]
    runtime ---|private sockets| ide[code-server]
    runtime ---|stdio per connection| shell[OpenSSH]
    runtime ---|loopback| app[Registered app or desktop]
  end
  runtime -->|outbound WSS · named services| gateway
```

### Bootstrap delivery

Server publishes a complete batch and includes its references, expiry and read capability in the existing create or start request. Configure these independent listeners and origins on every replica.

| Setting | Scope | Local example |
| --- | --- | --- |
| `GRASP_BOOTSTRAP_ADDR` | Server, private to Gateways | `127.0.0.1:8092` |
| `SBGW_BOOTSTRAP_SOURCE` | Gateway, HTTP(S) origin of the private reader or its load balancer | `http://127.0.0.1:8092` |
| `SBGW_BOOTSTRAP_ADDR` | Gateway, download listener only | `:8091` |
| `SBGW_BOOTSTRAP_URL` | Gateway, pool origin reachable from guests | `http://host.docker.internal:8091` |

Use trusted TLS termination for cross-host traffic. Allow guests only the pool download port for bootstrap. Keep control, private reads and storage inaccessible to guests. Use separate network policies for subsequent Runtime connections, MCP and artifact access. The Server reader handles only `GET` and `HEAD /internal/bootstrap/<ref>`. It rechecks the allocation owner, expiry, revocation and digest using shared state. Any healthy Server replica can serve the original bytes.

Gateway stores the sealed batch in its saved specification. A peer can verify the current ticket without contacting the issuing process. Each manifest pins the pool, instance, generation, batch and ordered file digests. A late or missing control reply leaves the accepted grant available until expiry. A new admission rotates the ticket. Guests never receive the source capability. Rebuild the level 5 image and runtime together.

Run `bash sandbox-gateway/scripts/test-pool-bootstrap.sh` with `TEST_POSTGRES_DSN` pointing at an isolated PostgreSQL Unix socket, e.g. `postgresql://tester@localhost/test?host=/run/test-pg`. The test requires Linux network namespace privileges, iproute2 and Python 3. It publishes two versions, waits for the publisher to exit, and runs the real image entrypoint in a loopback-only network with a second Gateway and a private HTTP reader over a Unix socket. The test logs the actual guest destinations.

Every Gateway requires `SBGW_CONTROL_ADDR` for its private HTTP listener.
Set each pool's `control_url` to an HTTP(S) origin reachable from Server.
Changing this origin leaves the pool ID and Runtime identity unchanged.
Restrict access to Server and trusted peer Gateways. For HTTPS, terminate TLS at the Gateway service.
The certificate must match the URL hostname. Set `ca_file` to a PEM bundle
to replace system roots for that pool only. This trust configuration is
independent of Runner registration trust.
The Server opens SSH, IDE, Terminal and Desktop streams on demand using
the saved pool, instance and current launch binding. The Gateway routes
each stream to the replica holding the Runner connection. Editor sign-in,
HTTP requests and WebSocket upgrades use the IDE service exclusively.
The Runner opens code-server on a private Unix socket. Only the public
SSH plugin needs an SSH listener on the Server. Desktop video and audio
use separate Desktop streams. Preview probes, HTTP requests and WebSocket
upgrades each open an Application stream to the registered port on the
current launch. External preview URLs open in the browser.

Of these project services, only Session keeps a loopback listener in the
Server process, on a dynamically assigned port. Keep the Server network
namespace isolated from untrusted workloads. CDP discovery and the
WebSocket upgrade each open a Browser stream bound to the same launch.
The Runner connects to Chromium at `127.0.0.1:9222` inside the sandbox.
Applications can still bind their own ports there.

## Coordinating Server and Gateway upgrades

Build Server, Gateway and the Runner bundle together for a fresh installation. An older replica
can still accept a delayed request after another replica closes the same
reservation. Keep all pools configured until outstanding requests settle.
After a lost create response, Server queries all pools concurrently. It
holds the slot until it finds the guest or all Gateways
[confirm closure of the reservation](gateway/docs/API.md#resolve-a-lost-create-response).
The check uses the existing Gateway database and pool credential.
Within one pool, a duplicate create for the same installation and reservation
returns HTTP 409 even after the first guest is deleted. Use the same recovery
procedure to find the original guest or confirm closure. A conflict alone
cannot release quota. Use a new reservation name for a new attempt.

## Replicated control plane

Use a shared Kubernetes cluster and namespace or a shared E2B provider for
all replicas of one pool. Docker requires one Gateway per database on loopback.
For Docker set `SBGW_CONTROL_ADDR=127.0.0.1:8090` and `SBGW_REDIS_URL`.
Leave `SBGW_STATE_KEY` unset. Docker keeps its single local lifecycle owner.
Both local Compose stacks provide a dedicated Redis 7 process with persistence
and TCP disabled. Only the Gateway mounts its Unix socket at
`unix:///run/gateway-redis/redis.sock`. For a standalone binary provide a
private Redis URL explicitly.
Separate Docker daemons cannot confirm deletion of each other's containers.

For Kubernetes and E2B, Server and Runner can reach any replica in the pool.
Leave both replica settings unset on a single Gateway. For multiple replicas,
give each process a unique name and every replica the same complete list.
For example, configure the first Gateway with

```sh
SBGW_REPLICA_ID=a
SBGW_REPLICA_ORIGINS=a=https://gw-a.internal,b=https://gw-b.internal
```

Use `SBGW_REPLICA_ID=b` on the second Gateway. Each private HTTPS origin must
reach exactly its named replica's HTTP control listener through a trusted TLS
terminator. Use certificates trusted by the Gateway system roots. Preserve
HTTP/1.1 Upgrade, the pool authorization and the Grasp headers. Disable retries
on stream requests. Keep the peer endpoints private and separate from the
pool load balancer. The Gateway never follows redirects or uses a peer
address supplied in Redis or a request.

Set `control_url: http://gateway:8090` on Server,
`SBGW_CONTROL_ADDR=:8090` on Gateway, and a stable `SBGW_POOL_ID`.
Server calls the lifecycle API with the pool bearer key. A lost response to a mutation does not trigger a
blind replay. Allow private control access only from trusted Server and pool Gateway pods. Use an encrypted
cluster network or service mesh across trust boundaries. Configure HTTP
readiness at `/readyz` and liveness at `/healthz` on the control port.
Forward the JSON response from `/healthz` unchanged. Server reads its
`driver` field to select the workspace backup and recovery method.

Provision a dedicated empty PostgreSQL database per pool. Every replica
of the pool needs identical values for these variables.

| Variable | Value |
|---|---|
| `SBGW_DB_DRIVER` | `postgres` |
| `SBGW_DB_DSN` | PostgreSQL URI for the pool |
| `SBGW_REDIS_URL` | Shared Redis URL for Runner routes and lifecycle coordination |
| `SBGW_STATE_KEY` | Base64 encoding of 32 random bytes, generated once |

### Pool identity and Server connections

On first startup, Gateway records a verification value in PostgreSQL under
`gateway/pool/v1`. The pool signing key (`SBGW_API_KEYS`) authenticates the
pool ID (`SBGW_POOL_ID`), driver and resource target. Every restart checks
the same record, even for an empty pool, before reconciliation, provider
maintenance or admission. Use a fresh database for this installation.
Gateway rejects earlier digests that included the Server list.

### Runner registration

Set `SBGW_RUNNER_URL=wss://pool.example.org/runner` on the Gateway.
Forward that exact path to its dedicated `SBGW_RUNNER_ADDR` listener.
Preserve WebSocket upgrades and the authorization and Grasp identity headers.
Keep headers out of logs. Only the public CA bundle in `SBGW_RUNNER_CA_FILE`
is injected into the sandbox for private PKI. Running sandboxes keep their
registration URL. Server scaling has no effect on it.

The Gateway assigns the pool, native instance, allocation credential and
launch generation. A retained Docker or Kubernetes restart refreshes the
generation alongside the download grant. Resuming the same live snapshot
keeps its launch.
Server uses the configured control origin to request a named service with
an HTTP/1.1 upgrade. Preserve `Upgrade: grasp-service` at private proxies.

A drain or temporary outage ends the registration. The Runner reconnects
to the same pool URL, which can route it to a different Gateway. The retry
window starts at 250 ms and doubles up to 15 s. Each wait is randomized
between half the window and the full window. A connection lasting more than
one minute resets the window. Only registration is retried. An existing
chat Worker keeps running while the sandbox stays up.

A file restore or an E2B checkpoint restored into another VM replaces both
the allocation credential and launch generation. The E2B Runner rereads the
provider-installed identity in `/run/grasp-e2b/runner` on each registration.
An unreadable identity prevents registration. A native pause of the same
E2B guest keeps the original identity.

Gateway checks the live provider before admitting a registration or opening
a service. Docker must report one running container for the allocation.
Kubernetes must report a bound PVC with a single active, ready Pod using
the saved workspace path. E2B must confirm the journaled guest, resources
and identity. An ambiguous or failed observation leaves the Runner offline.

A new project instance stays private until Server obtains the exclusive
workspace lease, restores files if needed, checks the saved project layout
and [confirms the writer](gateway/docs/API.md#project-workspace-recovery).
Project creation and subsequent shared access use the normal service path.

Kubernetes replicas must agree on the API server
address, namespace name and namespace UID. Create the sandbox namespace
before starting Gateway and grant the Gateway permission to read it, as in
[the RBAC example](deploy/k8s/rbac.example.yaml). Gateway reads the UID
directly from Kubernetes. Recreating the namespace changes its UID even if
the name stays the same. A running Gateway rechecks the UID at admission
and before writing sandbox resources. If the namespace disappears, begins
terminating or changes identity, both the HTTP readiness endpoint and the
Gateway readiness probe fail and new allocations are refused. Use a new pool
database for the new namespace.

E2B and AGS replicas must agree on the API origin,
dialect and provider API key. The pool and each encrypted journal entry
bind to a fingerprint of that credential. Even a second key for the same
account will fail validation. For a key change, drain the original pool
with the original key and provision a fresh pool database.

The pool also binds the sandbox traffic destination. Leave
`SBGW_E2B_SANDBOX_URL` empty on every replica to use provider-supplied
domains, or set the same proxy origin on every replica. Gateway compares
the scheme, host and effective port. DNS case, a trailing slash and
explicit default ports do not change the origin.

A mismatch blocks startup even when there are no sandboxes. Restore the
original settings for that database. For a different pool use a new database.
The pool signing key and `SBGW_STATE_KEY` serve different purposes. Generate
them independently and keep both with the installation's protected backups.

At startup, the first gateway to initialize the database records its
storage mode under a PostgreSQL lock. Plaintext and encrypted gateways
cannot share a database, even before the first sandbox is created or
after the last one has been deleted. To switch modes, provision a new
empty database.

In encrypted mode, each replica authenticates the installation's verification
record on startup and during readiness checks. Changing the key alone
will prevent startup. Restore the original key with the database.

Kubernetes and E2B require Redis and the state key even for one replica.
Back up the key separately. The database holds encrypted provider credentials, pending
snapshot operations and the environment used to restore workloads. The
provider owns the actual snapshot objects. There is no migration of earlier
local journals.

The lock for a sandbox spans its asynchronous provisioning worker. Other
replicas can process unrelated sandboxes. Redis ownership expires on worker
failure. A PostgreSQL advisory transaction prevents a second owner during
Redis failover. Losing that connection cancels the affected operation.
A periodic recovery pass skips busy guests and checks each interrupted
creation once. Subsequent passes pick up work that is still pending.

For Kubernetes, initial creation and cold restore each get a fresh operation
ID. If the Deployment request times out, the record stays in `creating`
while Server polls. Both the sandbox GET and periodic recovery can confirm
a delayed commit without resending the request. The Deployment must be ready
in the original namespace, belong to this installation and carry the same
operation ID. Its Runtime Secret must be attached and match the stored
binding. Cold restore keeps the archive authoritative until confirmation.
After the configured `SBGW_FINALIZE_TIMEOUT_SEC` window, an unconfirmed
allocation can report an error and still be recognized if it appears later.
A slow Kubernetes probe has a two-second budget. GET uses a separate
budget to read the persisted state under the same lock.

Before each Secret, PVC or Deployment write during initial creation, cold
restore or reinstall, Gateway records the operation ID and target resource
in PostgreSQL. If the checkpoint fails, Gateway stops before sending the
write. Reusing a PVC requires no new write. If a replica stops before
receiving a response, its successor checks the recorded step.

During reinstall, Gateway creates the Secret only if the lookup reports
it missing. For an existing Secret, Gateway records its UID and updates
it with that UID and resource version. The original UID alone cannot
confirm the write. The Secret must also carry the new operation ID.

During initial creation, a matching Secret or PVC confirms an interruption
only when it is the last recorded step. Gateway immediately reports
`error` and retains the operation ID and resource for DELETE. There is no
archive to restore. If the write remains unconfirmed, Gateway continues
checking the original request. Once the Deployment step is recorded,
only the ready workload and its binding can confirm creation.

If a Secret or PVC write times out during cold restore, no Deployment
request follows. While that write is unconfirmed, a new start returns HTTP
503 with `error_code=restore_pending`. A poll or recovery pass reports a
retryable error as soon as it confirms the write or the window expires.
Server can also retry directly with fresh inputs. A poll alone never
creates a workload.

Retry a failed cold rollout through `POST /api/v1/sandboxes/{id}/start`.
Server publishes new Runtime and configuration grants for the request.
When the saved attempt used download URLs, a start without refreshed
inputs returns HTTP 400. This applies even after Kubernetes rejected the
last create request and Gateway cleared its operation ID.
For an unconfirmed rollout that needs new download URLs, a reinstall
with `preserveData=true` also returns HTTP 400. The reinstall endpoint
only accepts a storage choice. For workloads without download URLs,
preserve-data reinstall remains available for a matching unready Deployment.

Gateway checks the saved binding, volume, namespace and operation before
replacing an unready Deployment. It keeps the PVC. The delete is conditional
on the Deployment UID and resource version. After an initial miss the
worker checks again with the original binding and operation ID. If either
check finds the matching Deployment ready, Gateway can adopt it without
another create request. When the first check finds it ready, the start
handler confirms the binding and saves `running` before returning HTTP 200.
If the matching Deployment appeared late and is still unready, the worker
uses the same conditional replacement process with the new start inputs.

If two cold restores time out, the first request can still acquire the
name before the second one. An earlier Secret or PVC does not confirm
the current request or shorten its confirmation window. On retry, Gateway
checks the resource kind, operation and ownership against the saved
requests and retained UIDs. It keeps the workspace PVC. Even a ready
Deployment from an earlier attempt cannot confirm the current binding.
Gateway records which write committed before conditionally removing that
Deployment. If the next inventory lookup fails, another replica can retry
without waiting again for the removed object. A separate outstanding
request remains tracked through startup and cancellation.

A retry can time out while updating the same Secret, leaving the first
attempt's credentials in place. Before rotating credentials, Gateway
records the verified Secret's resource version and public Runtime binding
alongside its UID and operation ID. A matching old Secret can authorize
cleanup of its own late Deployment only. Adopting a ready Deployment
still requires the current operation and binding.

Cancelling an uncertain create or dispatched reinstall persists `deleting`
and blocks registration. Before replacing a workload, Gateway records the
original resource UIDs and operation IDs. It checkpoints removal of the old
workload and each subsequent Secret, PVC and Deployment step. An explicit
DELETE checks ownership and uses UID and resource version preconditions.
Deleting an old Secret does not confirm that a timed-out POST for its
replacement has settled.

When a reinstall or cold restore follows an ambiguous write, Gateway saves
each outstanding operation ID and resource kind in PostgreSQL. Two empty
reads during a cold restore retry cannot rule out a delayed POST. A
reinstall checks the inventory again after saving the new ID. A late object must
match a known request and pass the ownership checks before removal. A
failed volume removal or a successful later rollout can still leave an
earlier request outstanding. Gateway records which requests it confirmed
before deleting their objects. If cleanup fails partway through, another
replica can retry without waiting again for a confirmed write.

An explicit admission rejection settles that write. Earlier successful
steps may still require cleanup. A Secret update fenced by UID and
resource version can no longer take effect once a later update succeeds
or the original UID is gone. Neither event settles a separate pending POST.

After an archive stop, the regular recovery pass keeps checking outstanding
writes even with orphan collection disabled. It only removes matching late
resources and keeps the stopped record available for restore. Recovery and
start use the same lifecycle lock. Once a restore starts, the recovery pass
checks the current operation before taking any action.

If a cold restore fails definitively, an earlier restore or reinstall can
still create a Deployment. With the workload released and no active request,
Gateway checks the installation, sandbox and recorded operation, then saves
the observed UID before conditionally deleting that Deployment. The original
error, archive and workspace volume remain available. Only an explicit start
retries the restore.

While any tracked write is still awaiting confirmation, DELETE returns HTTP
503 with `error_code=delete_pending`. Keep the capacity reservation until cleanup
succeeds. Gateway retires the record after removing the matching object
or observing absence after one finalization window from cancellation.
A lookup that began before the deadline requires another check even if
cleanup finishes later. Repeated requests and temporary lookup errors
preserve the original cancellation time.

The [minimal role](deploy/k8s/rbac.example.yaml) supports cleanup by
Secret name. Where the Gateway already has `list` on Secrets in the dedicated
sandbox namespace, the orphan sweep also requests metadata for Secrets
labelled with its installation ID. This discovers untracked Secrets left
without a Deployment or PVC. Granting that verb allows access to all
Secrets in the namespace. Keep unrelated credentials outside it.
The optional Secret metadata request has a five-second limit, reduced
to one fifth of the remaining sweep time when that is shorter.
A temporary Secret inventory failure is reported even when the sweep
can process Deployment and PVC candidates. Each candidate still requires
a fresh check of the database record and resource ownership under the
sandbox lifecycle lock.

A definitive Kubernetes write rejection settles that step. Check the
[sandbox error](gateway/docs/API.md#reinstall) for the affected resource
and any recognized reason. Resolve a quota or validation failure before
retrying. Gateway still tracks earlier writes that could arrive late.

If a reinstall was interrupted, the gateway checks the replacement ID
on the provider workload. A temporary lookup failure schedules another
check without replaying the reinstall. A mismatch leaves the sandbox in
an error state. The gateway keeps checking the saved operation ID. A late
Deployment can become ready and register automatically when its ID matches.
The old instance cannot register using the replacement binding. Verify the
workspace retention choice before retrying manually.

For E2B, a reinstall request with `preserveData=true` returns HTTP 400
before changing the running instance's Runtime credentials. The gateway
never retries these requests with data preservation disabled. It waits
for a provider slot and loads the journal before rotating the binding.
A timeout in this queue preserves the previous binding. Temporary readiness
errors after replacement trigger another status check.

E2B uses Redis to track successful renewals per journal revision. Guests
with shorter remaining leases normally go first. Each replica gives a
new guest that timed out on a shortened lookup priority and a full lookup
window on retry. Guests that exhausted a full window without a recorded
renewal move behind the others. Equal priorities and deadlines rotate.
The renewal POST uses the time left after the GET. A POST timeout counts
as using the full window. Only an expired short GET gets priority.
Paused guests do not consume renewal time. Each replica reserves eight
provider slots for renewals and four for other provider work.

Status checks, log downloads and orphan inventory release the provider
lock before remote reads. Before publishing a status, Gateway reacquires
the lock and checks the journal revision and provider ID. Successful running
status probes can be reused for two seconds while the revision is unchanged.
The orphan collector skips IDs already present in the database and continues
checking other candidates if a lookup fails. It processes each candidate
as it is confirmed, verifying database absence, journal revision and
provider identity before deletion. Each lookup has a bounded share of the
sweep deadline. Redis stores the last attempted ID for the next sweep.
If the provider reports a missing VM (HTTP 404), an orphan journal can
still own snapshots. After the same checks, cleanup retires those snapshots
and the journal. A managed guest retains its recovery points. Provider
errors and ownership conflicts prevent cleanup.

Recovery and deletion retries use separate workers. Each background
attempt has a 20-second deadline. Replicas share a cursor for each queue
and resume after the last attempted sandbox ID, even as new guests arrive.
A single-process gateway retries the initial inventory until it succeeds.
It revisits IDs skipped on timeout and rechecks readiness after a failed
database read or status write during creation or resume. Its local deletion
cursor advances across timeouts, even with orphan collection disabled.
Explicit deletion still waits for confirmation. An unknown or different
Kubernetes namespace UID prevents deletion of the database record.

Each replica opens at most 32 PostgreSQL connections. Up to 24 can hold
coordination locks, leaving at least eight slots for ordinary queries.
Size the database for all replicas, including extra pods during a rollout.
New lifecycle operations require both PostgreSQL and Redis.

On SIGTERM or SIGINT the HTTP control endpoint stops reporting readiness
and allows up to 10 seconds for requests to finish. Once scans stop, the
gateway gives asynchronous provisioning up to 12 seconds to finish before
cancelling outstanding work and closing the driver. A surviving replica
can recover unfinished records on the next pass.

## Set up an isolated pool

Build the Server, runtime bundle and resource controller from the same
checkout. The Gateway uses the resource controller binary with the environment
below. Set the two pool credentials from the same independently generated
secret of at least 32 random bytes. Use a different secret for each pool.
Keep this secret stable across restarts. Rotation requires replacing the
active allocations and a fresh pool. Do not put it in sandbox.env.

In the Grasp configuration, set these fields in addition to the usual
database, installation secrets and reachable MCP and bundle origins.

```yaml
sandbox:
  pools:
    - id: west
      control_url: http://127.0.0.1:8090
      api_key_env: GRASP_WEST_POOL_SECRET
  default_pool: west
plugins:
  ssh-gateway:
    enabled: true
    listen: ":2222"
    public_host: ssh.example.org
    public_port: 22
    host_key_path: /run/grasp-keys/gateway
```

Expose TCP 22 on the SSH ingress and forward it to the **Server** on 2222.
Keep the Server SSH host key persistent. Each user registers their own key
in Grasp. The sandbox uses the existing OpenSSH policy in inetd mode.
After a Runner disconnect, reconnect with the same sandbox username. The
Server verifies access again and obtains a new workspace lease. Revoking
the user key or losing the lease closes that connection and releases its
stream. The built-in terminal checks project ownership and requests a
Terminal stream for each PTY. It uses SSH authentication and window changes
inside that stream. File operations use the SSH service. Both work without
the public plugin. Reopen the editor and terminal in the same sandbox
after a disconnect. A new shell starts in the existing workspace.
Keep the standard code-server password and project API authentication enabled.

For the Gateway, supply the following environment variables through the
deployment platform. Map the secret to `SBGW_API_KEYS` as one value.

```sh
export SBGW_POOL_ID=west
export SBGW_RUNNER_ADDR=127.0.0.1:8093
export SBGW_RUNNER_URL=wss://pool.example.org/runner
export SBGW_DRIVER=docker
export SBGW_CONTROL_ADDR=127.0.0.1:8090
export SBGW_BOOTSTRAP_ADDR=:8091
export SBGW_BOOTSTRAP_URL=https://pool.example.org
export SBGW_BOOTSTRAP_SOURCE=http://127.0.0.1:8092
export SBGW_DB_DSN='postgresql://grasp_gateway@db.example.com:5432/grasp_gateway?sslmode=verify-full'
# Supply PGPASSWORD through the deployment secret.
export SBGW_DOCKER_IMAGE=universal-sandbox:local
exec sandbox-gateway
```

Probe each replica on its private control address. In the Compose examples,
run `curl -q -fsS --noproxy '*' http://127.0.0.1:8090/readyz` inside the Gateway
container. Use the matching Gateway image, which includes curl. Kubernetes
uses native HTTP probes. Keep the control port off the public ingress.

All drivers require PostgreSQL and Redis for readiness. If Docker loses
either dependency, `/readyz` returns 503 until a probe can reach both again.
`/healthz` still returns 200 with the driver name.

On SIGTERM or SIGINT, `/readyz` and new control operations return 503.
`/healthz` keeps returning 200 with the driver until admitted requests finish
or their 10-second HTTP drain expires. Further signals leave the deadline
unchanged. Allow 30 seconds for termination to include background provisioning
cleanup after the listener closes.

Keep each pool's storage and credentials separate. E2B uses the authenticated provider API for bootstrapping and lifecycle.
Project traffic uses the guest Runtime link.

For local Docker use `./start.sh dev`. Without TLS ingress set
`SBGW_RUNNER_TLS_DIR` on Gateway to the directory with `tls.crt` and
`tls.key`. Only the TLS terminator needs the private key.

## Availability across pools

Server starts reconciliation once one configured Gateway answers its capability
probe. New allocations use the authorized pool, or the configured default
if no pool is specified. An offline selection fails. Restore that pool before retrying. Other pools
continue to serve their existing projects. An unavailable pool reports unknown
live status. Its missing inventory cannot release reservations or retire local
adapters. The server can adopt a confirmed allocation in an available pool.
Unconfirmed creates without a pool-qualified ID retain their quota until they
can be accounted for.

Use the root `docker-compose.yml` through `./start.sh dev -d` for development
and `compose.release.yaml` for published images. Both start the Gateway with
its loopback control address, pool ID, registration URL and secret.

## Runner connection ownership

All drivers require `SBGW_REDIS_URL`, including a single Gateway. Configure
the same private Redis for every replica serving a pool. Redis unavailability
fails readiness and new stream admission. The existing pool credential,
allocation and launch checks still apply before accepting a connection.

A successful registration replaces the record for that installation, pool and
instance. It contains the pool, instance, launch binding, Gateway process ID
and a fresh connection ID. Reconnecting within a launch keeps the binding.
Each owner renews its 30-second lease every 10 seconds. Both renewal and
release compare the complete record atomically. Only a new registration
can create an expired route. No credentials or execution results are stored
in the route.

Every configured replica can report `runnerOnline` in list and detail responses.
A remote lease may still appear online until expiry after a crash. Each open
checks the current allocation again. The Gateway either dispatches locally or
forwards once to the recorded holder with the original operation ID, process
ID and expected connection. The holder checks the launch, lease and exact
local session before writing the request. It never forwards. A mismatch
before dispatch returns 409 with `Grasp-Result: relocate`. A missing open
acknowledgement gives an unknown outcome. Neither hop retries the request.
Opening a stream does not acknowledge a business action. For a managed chat,
Server opens the Turn service with a stable operation derived from the saved
user message ID. Runner checks that the signed request names the same initial
operation. Only the bound Worker can acknowledge admission.

A Runner advertising `X-Grasp-Turn-Reuse: v1` on a signed Chat binding can
accept `reuse=v1` on the signed Turn start. It echoes the header on the
WebSocket upgrade. Without both confirmations Server uses one stream per
operation. The first turn still prepares the native session over `/ws`.
Every subsequent turn refreshes its signed binding. After a matching
`turn/released`, the same Server can reuse the Turn WebSocket for the same
launch, Chat and Worker generation. Context resets require fresh preparation.

The initial start carries the tool grant in private headers. On reuse,
Server sends a binary `NextTurn` frame with a new operation ID, a higher
epoch and the new grant. Runner consumes the grant, revokes the preceding
authority even when the new turn has no tools, and forwards only the start
command to the Worker. Controls must match the current operation and epoch.
The Gateway checks connection ownership throughout the stream. A released
socket expires after the idle interval and cannot keep a Worker alive.

A closed idle socket can be replaced before dispatch. After an uncertain
write, recovery opens an observation stream with the original operation
and Worker generation. It carries no prompt. A replacement Worker cannot
settle its predecessor's turn.

The dispatch checkpoint pins the Gateway launch and the Chat. The Worker
generation combines a per-process Runner boot ID with a per-Worker ID.
Reconnecting the same Runner preserves both. For a missing or replaced
Worker, the supervisor can return HTTP 410 with `X-Grasp-Turn-Loss` on the
signed observation. The proof covers the full URI, original generation,
current boot and current slot using the per-sandbox secret. Binding changes
in progress and bare HTTP statuses provide no evidence of process loss.
An existing terminal receipt survives that loss. Recovery never starts a
replacement to replay the operation.

The signed observe URL includes `after=N`, the last contiguous position
confirmed by the Server for that operation. The Worker echoes it and sends
only the suffix. The same one-based `turnSeq` identifies an event in both the
receipt and the live stream, including tool events and `prompt_done`.
Gateway forwards the stream unchanged. Server stores temporary output using
`GRASP_REDIS_URL` independently of Gateway route ownership.

A continuous cursor and `turn/accepted` establish progress and admission.
Only a committed assistant reply authorizes `turn/ack`. The original Worker
retains the numbered output in memory and sends `turn/confirm` until it
receives that ACK. A lost connection ends its reminder loop. A Server
reopens the signed Turn observation with `final=1` and `after` set to the
original `prompt_done` position. This exchange carries no prompt, tool
authorization or event log. The Worker requests confirmation again or
returns `turn/released` with the saved reply ID if the ACK already arrived.
Gateway applies the same connection ownership checks to delivery as to
other Turn commands. Server and Runtime must use the same protocol.

When another replica takes ownership, a new request through the old replica
can still reach the new holder. Open Session and Turn streams stay bound
to their original connection. The holder checks ownership at the WebSocket
upgrade and before delivering each client command, even before the next
lease renewal. This includes both Turn start and observation. A stale stream
cannot start, cancel, steer or acknowledge a turn. Reattach to a running turn on the same
Worker using its original operation ID. A Session open ID identifies only
the transport request.

## Network and lifecycle

- The Gateway issues a fresh credential for each allocation. It verifies the
  pool, instance, current allocation and launch generation on every registration.
  The pool key stays on Server and Gateway.
- A running provider is usable once its Runner is online. Disconnection
  leaves the provider running. Server waits for the original pool and
  creates no replacement allocation. Interrupted streams are never replayed.
- Use a separate endpoint and grant for MCP, artifacts and authorized references.
  Keep these callbacks independent of the bootstrap and registration listeners.
- Before releasing a Docker or Kubernetes workspace, Server checks the
  owning pool for `capabilities.guardedFileStop`. Gateway prepares a one-time
  ticket. Server confirms it only after verifying the archive and checking
  for late writes. E2B uses its own snapshot pause operation.
- Grasp handles path preview HTML and the picker at the HTTP edge. The
  application listens on loopback. Runtime accepts named services and a
  validated local application port. It accepts no target host or socket path.
  Use the Server preview path or configure a dedicated wildcard preview domain.
- Runtime owns the project API and launches code-server on demand. Update
  the bundle through cold recreation. Live service replacement through SSH
  is disabled in Gateway installations.

## Validation boundaries

Run `sandbox-gateway/scripts/test-runner-registration.sh` on Linux with a
private PostgreSQL Unix socket in `TEST_POSTGRES_DSN`, a dedicated Redis 7
Unix socket in `TEST_REDIS_URL` (for example `unix:///run/test-redis/redis.sock`),
network namespace and
chroot privileges, nftables and iproute2. The test restricts the daemon UID
to the Gateway WSS port and exercises one to three Server clients, disconnect,
re-registration, session replies and activity. The SSH case switches the
Runner and the control entry between two Gateways. A compiled Server and
an SSH client write and read a marker across reconnects, then check that
revoking one user key releases its lease and leaves a neighboring stream
usable. The interactive case opens two editors and PTYs in separate roots.
The test writes distinct markers, checks sizes of 52 by 142 and 53 by 143,
then breaks each WSS in turn. It checks the surviving peer, reconnects
through the opposite replica and verifies that no streams remain on close.
Each daemon uses a test editor and an inetd SSH peer inside its private root.

The automated suites include
credential rejection, service dispatch, half-close, cancellation, cold
recreation and Kubernetes API fixtures. Run each module from its directory.

```sh
(cd sandbox-gateway/link && go test -race ./...)
(cd sandbox-gateway/gateway && go test -race ./...)
(cd sandbox-gateway/sandbox && go test -race ./internal/daemon)
go test -race ./plugins/sandbox/gateway ./plugins/ssh-gateway/...
```

Before production cutover, verify shared-database ownership and stale
writer exclusion across live Server replicas, storage restoration on a real
cluster, provider pause and resume with refreshed identity, desktop client
behavior and the Server's connection and bandwidth limits. A container
recreation only tests the transport lifecycle. It does not prove that the
application archive was restored.

### Test workspace recovery on a live provider

For a fresh Kubernetes installation use the [disposable dual-Gateway exercise](deploy/k8s/README.md#6-一次性单机双副本验收).
It runs only the workspace test and coordinates the replica checkpoints.
It does not use an existing kubeconfig or E2B credentials.

`TestLiveRunnerWorkspaceResume` creates and destroys a real sandbox. Use a
dedicated test pool with its own state. The provider can charge for the
workload. No model key is required. The test checks the reported driver before
allocating. Run only the named test, since other live tests start coding agents.

1. Build the bundle with `./scripts/build-sandbox-runtime.sh /tmp/grasp-test-runtime`.
   Prepare a matching guest image or E2B template. For Kubernetes apply the
   [example RBAC](deploy/k8s/rbac.example.yaml) to the test cluster and select
   a working StorageClass.
2. Start a dedicated Gateway with `SBGW_POOL_ID=local`, a unique pool key
   in `SBGW_API_KEYS`, the bootstrap and registration settings above and
   the test provider credentials. Set `SBGW_BOOTSTRAP_SOURCE` to the private
   test reader. Keep the control listener private.
3. Set the same pool key in `GRASP_GATEWAY_SECRET` in the test process.
   For another pool ID set `GRASP_LIVE_POOL` to that exact name. Set
   `TEST_POSTGRES_DSN` to a disposable Server test database for the isolated
   schema fixture. The Gateway inventory must use its own database.

```sh
export GRASP_LIVE_GATEWAY=http://127.0.0.1:8090
export GRASP_LIVE_RESUME_DRIVER=kubernetes  # docker, kubernetes or e2b
export GRASP_RUNTIME_BUNDLE=/tmp/grasp-test-runtime/sandbox-runtime.tgz
export GRASP_LIVE_INJECT_LISTEN=127.0.0.1:9080
go test -count=1 -timeout=25m -v ./plugins/sandbox/gateway -run '^TestLiveRunnerWorkspaceResume$'
```

The test writes a random file through the Runtime SSH stream. On Docker and
Kubernetes it archives the workspace outside the guest, seals and rechecks
the mount, releases the workload, recreates it and restores the archive.
On E2B it requests native pause with one recovery point and resumes the
same allocation. Both paths check the file and Runtime activity after wake.
Check the test pool for leftover allocations if the test process is killed.
Use the installation's own backup store, Ingress, IDE and desktop for the
remaining deployment checks.
