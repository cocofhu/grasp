# Grasp Gateway contract

The Gateway owns its pool's provider, allocation database, profiles and lifecycle.
Server uses private HTTP(S) for control and named service streams. The Runner
inside each sandbox maintains one outbound WSS connection to that Gateway.
It keeps the project API on a private Unix socket. Adding Server replicas
does not change the guest configuration or connection count.

## Local stack

Use `./start.sh dev` with fresh storage. The Gateway terminates TLS for
`wss://host.docker.internal:18443/runner`. It serves bootstrap downloads on
8091 with a short grant and contacts the private Server reader on 8092.
Keep independently authorized MCP, artifact and reference endpoints reachable.

## Resource pools

Under `sandbox.pools`, give each entry a stable `id`, an HTTP(S) origin in
`control_url` and an independent secret via `api_key_env`. HTTPS uses system
roots unless `ca_file` selects a private PEM bundle for that pool. Set
`SBGW_CONTROL_ADDR` on each Gateway. Docker listens only on a loopback IP.
With multiple pools, set `sandbox.default_pool`. Existing allocations stay bound to their
original pool. Configure the pool ID in `SBGW_POOL_ID` and the secret in
`SBGW_API_KEYS`. Set `SBGW_RUNNER_URL` to the pool WSS URL and `SBGW_RUNNER_ADDR`
to the Gateway listener for this path. Kubernetes and E2B support
[replicated project traffic](sandbox-gateway/GATEWAY.md#replicated-control-plane)
with `SBGW_REPLICA_ID` and `SBGW_REPLICA_ORIGINS`. Docker runs one Gateway.
Probe each private control listener with `GET /readyz` for admission and
`GET /healthz` for liveness. During shutdown the former returns 503 and the
latter still reports the driver while admitted requests complete.

After a Gateway drains or becomes unreachable, the Runner retries the same
pool endpoint. A replacement registration fences new commands on existing
sessions. See [Runner connection ownership](sandbox-gateway/GATEWAY.md#runner-connection-ownership)
for retry timing and how to reattach to a running operation.

See [setup and health checks](sandbox-gateway/GATEWAY.md),
[the internal control protocol](sandbox-gateway/gateway/docs/API.md) and
[the configuration reference](CONFIGURATION.md).

## Published images

The resource controller image and binary retain the sandbox-gateway artifact name.
Use matched builds of Server, Runner and the Runtime bundle. The environment
image must provide a compatible bootstrap and project tools.
