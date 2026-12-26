# Grasp Runner contract

Each resource pool has one Runner. It owns the provider, persistent allocation database,
environment profiles and lifecycle operations. Server sends authenticated HTTP(S)
requests to that pool. The sandbox Runtime opens an authenticated WebSocket
for chat, terminal, IDE, desktop, activity and registered applications. Server verifies the current allocation
before admitting a Runtime and routes browser requests to its named services.

## Local stack

Use `./start.sh dev` for local source builds. Use fresh persistent storage for this schema.
Server can accept Runtime connections on its application ingress or on a dedicated TLS listener.
The Runtime origin must accept WebSocket upgrades during startup.

## Resource pools

Under `sandbox.runners`, give each entry a stable `id`, an HTTP(S) origin in
`control_url` and an independent secret via `api_key_env`. HTTPS uses system
roots unless `ca_file` selects a private PEM bundle for that pool. Set
`SBGW_CONTROL_ADDR` on each Gateway. Docker listens only on a loopback IP.
With multiple pools, set `sandbox.default_runner`. Existing allocations stay bound to their
original pool. Configure the pool ID in `GRASP_RUNNER_ID` and the secret in
`SBGW_API_KEYS`. The Gateway passes `GRASP_RUNNER_SERVERS` to each Runtime for
its outbound data connection. The Gateway makes no control connection to Server.
Probe each private control listener with `GET /readyz` for admission and
`GET /healthz` for liveness. During shutdown the former returns 503 and the
latter still reports the driver while admitted requests complete.

See [setup and health checks](sandbox-gateway/RUNNER.md),
[the internal control protocol](sandbox-gateway/gateway/docs/API.md) and
[the configuration reference](CONFIGURATION.md).

## Published images

The resource controller image and binary retain the sandbox-gateway artifact name.
Use matched builds of Server, Runner and the Runtime bundle. The environment
image must provide a compatible bootstrap and project tools.
