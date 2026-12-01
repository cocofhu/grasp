---
title: Connect public cloud sandboxes
navTitle: Public cloud sandboxes
description: Connect a cloud vendor's sandboxes through an E2B-compatible service or your own adapter gateway, with the minimum gateway contract, runtime bootstrap, data channel and named connections.
section: deploy
order: 19
keywords: [Tencent Cloud, AGS, public cloud, cloud sandbox, adapter gateway, gateway contract, E2B, named connections, gateways, default_gateway, v2, grasp doctor]
---

![Animation: an adapter gateway exposes health, create, get, list, logs, delete and an optional v2 connect endpoint to Grasp. grasp doctor --run-demo creates a sandbox through runtime injection and cleans up. The gateway translates requests to the vendor API, and each item is checked at the end.](/assets/help/video/deploy-cloud-en.mp4)

Grasp never calls a cloud vendor's API directly; it creates and connects sandboxes through a **gateway**. Each gateway deployment runs one driver, and one Grasp can register several gateways. Pick the approach that fits your service:

| Your service | Approach |
| --- | --- |
| E2B Cloud or an E2B-compatible service | Use the repository's E2B driver, see [E2B deployment](/en/help/deploy-e2b/) |
| Tencent Cloud Agent Sandbox (AGS) | Use the E2B driver with `e2b.dialect: tencent-ags` and publish the image as a sandbox tool, see [Connect Tencent Cloud Agent Sandbox](/en/help/deploy-ags/) |
| Another vendor's sandbox API | Write an adapter gateway that implements the minimum contract below and translates to the vendor API |

## Minimum gateway contract {#contract}

| Capability | Endpoint |
| --- | --- |
| Health | `GET /healthz` returns 2xx |
| Create | `POST /api/v1/sandboxes` accepts image, env, labels, ports, resources and `config.bundleUrl`; returns `202` with status `creating`, optionally `pulling` while the image downloads |
| Get | `GET /api/v1/sandboxes/{id}` returns status and endpoints |
| List | `GET /api/v1/sandboxes?label=key:value`, labels combined with AND |
| Delete | `DELETE /api/v1/sandboxes/{id}` returns 2xx |
| Logs | `GET /api/v1/sandboxes/{id}/logs?tail=` returns `{content}`; `501` when unsupported |
| Ready | Status `running` with a `session` endpoint |
| Auth | Bearer token: `SBGW_API_KEYS` on the gateway, `GRASP_SANDBOX_GATEWAY_API_KEY` in Grasp |

See the repository's [gateway contract](https://github.com/cocofhu/grasp/blob/main/GATEWAY.md#minimum-compatible-api) for details.

## What the sandbox needs {#runtime}

- The image holds only the environment and `/grasp-bootstrap.sh` as its entrypoint. Grasp passes `GRASP_RUNTIME_URL` and download credentials in the create request's environment; the bootstrap downloads the runtime bundle and starts it, and exits 1 without it.
- Running sandboxes get runtime updates over SSH. Exit code 4 means the bundle needs a newer image, so **upgrade the Grasp server before switching to a new image**.
- The sandbox must reach `server.mcp_advertise` from inside, for runtime, config, artifact downloads and MCP callbacks. The data channel doesn't replace that route.

## Data channel {#data-plane}

SSH, session and IDE can connect directly, each with its own auth. When Grasp is outside the vendor network, the gateway can implement the optional **authenticated v2 channel**:

- `GET /api/v2/info` advertises protocol, ports, profiles and capabilities;
- `GET /api/v2/sandboxes/{nativeID}/connect/{guestPort}` upgrades to `grasp-tcp-v1`, carrying every service;
- reverse proxies in between must forward WebSocket upgrades and allow long connections;
- CDP and noVNC stay private, and browsers keep using Grasp's session authorization.

See the [data channel protocol](https://github.com/cocofhu/grasp/blob/main/sandbox-gateway/gateway/docs/API.md#authenticated-tcp-transport-v2).

## Register several gateways in Grasp {#named-connections}

```yaml
sandbox:
  gateway_url: https://gateway-docker.example.test
  gateway_transport: gateway
  gateways:
    - id: docker-v1
      url: https://gateway-docker.example.test
      api_key_env: DOCKER_GATEWAY_KEY
    - id: cloud-v1
      url: https://gateway-cloud.example.test
      api_key_env: CLOUD_GATEWAY_KEY
      profile: standard
  default_gateway: cloud-v1
```

- New sandboxes use `default_gateway` (or `GRASP_SANDBOX_DEFAULT_GATEWAY`); existing sandboxes keep the connection they were created with, and workspaces are not migrated.
- A connection's `id` is encoded in sandbox IDs as a permanent routing key. Don't rename or repoint it while its sandboxes exist.
- Named connections default to `gateway` transport; keys stay on the server and never reach browser URLs or sandbox environments.
- Restart Grasp after changing connections or the default.

## Acceptance {#verify}

```bash
grasp doctor --run-demo
```

It checks gateway health, creates a sandbox through Grasp's normal runtime-injection path, checks artifact isolation, and cleans up. Then confirm the terminal, Agent round trip, IDE, preview and post-delete cleanup with a real session, plus the v2 channel for private networks.
