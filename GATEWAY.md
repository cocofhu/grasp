# Grasp Runner contract

Each resource pool has one Runner. It owns the provider, persistent allocation database,
environment profiles and lifecycle operations. Server sends authenticated HTTP(S)
requests to that pool. The sandbox Runtime opens an authenticated WebSocket
for chat, terminal, IDE, desktop, activity and registered applications. Server verifies the current allocation
before admitting a Runtime and routes browser requests to its named services.

## Local stack

Use `./start.sh dev` for local source builds. Use fresh persistent storage for this schema.
Server can serve machine links on its application ingress or on a dedicated TLS listener.
Keep the application, machine and bundle origins reachable by their intended clients.
Machine links must accept upgrades during startup.

## Resource pools

Under `sandbox.runners`, give each entry a stable `id`, an HTTP(S) origin in
`control_url` and an independent secret via `api_key_env`. HTTPS uses system
roots unless `ca_file` selects a private PEM bundle for that pool. Set
`SBGW_CONTROL_ADDR` on each Gateway. Docker listens only on a loopback IP.
With multiple pools, set `sandbox.default_runner`. Existing allocations stay bound to their
original pool. The Runner reads `GRASP_RUNNER_ID`, `GRASP_RUNNER_SERVERS` and `SBGW_API_KEYS`.
Use `sandbox-gateway -healthcheck` in the Runner service environment.

See [setup and health checks](sandbox-gateway/RUNNER.md),
[the internal control protocol](sandbox-gateway/gateway/docs/API.md) and
[the configuration reference](CONFIGURATION.md).

## Published images

The resource controller image and binary retain the sandbox-gateway artifact name.
Use matched builds of Server, Runner and the Runtime bundle. The environment
image must provide a compatible bootstrap and project tools.
