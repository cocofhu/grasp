---
title: Connect public cloud sandboxes
navTitle: Public cloud sandboxes
description: Integrate cloud vendor sandboxes via an E2B-compatible service or a custom adapter gateway, covering the minimum gateway contract, runtime bootstrap, v2 data channel, and named gateways.
section: deploy
order: 19
keywords: [Tencent Cloud, AGS, public cloud, cloud sandbox, adapter gateway, gateway contract, E2B, named connections, gateways, default_gateway, v2, grasp doctor]
---

![Animation: an adapter gateway exposes health, create, get, list, logs, delete and an optional v2 connect endpoint to Grasp. grasp doctor --run-demo creates a sandbox through runtime injection and cleans up. The gateway translates requests to the vendor API, and each item is checked at the end.](/assets/help/video/deploy-cloud-en.mp4)

Grasp never calls cloud vendor APIs directly; every sandbox is provisioned and reached through a **sandbox gateway**. Each gateway deployment runs one driver, and a single Grasp server can register multiple named gateways. Choose the path matching your provider:

| Target service | Integration path |
| --- | --- |
| E2B Cloud or an E2B-compatible service | Use the built-in E2B driver; see [E2B deployment](/en/help/deploy-e2b/) |
| Tencent Cloud Agent Sandbox (AGS) | Use the E2B driver with `e2b.dialect: tencent-ags` and publish images as sandbox tools; see [Connect Tencent Cloud Agent Sandbox](/en/help/deploy-ags/) |
| Another vendor's sandbox API | Implement a lightweight adapter gateway satisfying the minimum contract below to translate requests to the vendor API |

## Minimum gateway contract {#contract}

| Capability | Endpoint |
| --- | --- |
| Health | `GET /healthz` returns `2xx` |
| Create | `POST /api/v1/sandboxes` accepts image, env, labels, ports, resources, and `config.bundleUrl`; returns `202` with status `creating` (or `pulling` while pulling images) |
| Get | `GET /api/v1/sandboxes/{id}` returns status and endpoints |
| List | `GET /api/v1/sandboxes?label=key:value`, combining multiple labels with AND |
| Delete | `DELETE /api/v1/sandboxes/{id}` returns `2xx` |
| Logs | `GET /api/v1/sandboxes/{id}/logs?tail=` returns `{content}`, or `501` if unsupported |
| Ready | Status `running` with a populated `session` endpoint |
| Auth | Bearer token: `SBGW_API_KEYS` on the gateway, `GRASP_SANDBOX_GATEWAY_API_KEY` in Grasp |

See the repository's [gateway contract](https://github.com/cocofhu/grasp/blob/main/GATEWAY.md#minimum-compatible-api) for full schemas.

## Sandbox runtime requirements {#runtime}

- The container image ships only the base environment and `/grasp-bootstrap.sh` as its entrypoint. Grasp injects `GRASP_RUNTIME_URL` and download credentials into the create request's environment; the bootstrap downloads and starts the runtime bundle, exiting with code `1` if unavailable.
- Running sandboxes receive runtime updates over SSH. Exit code `4` indicates that the runtime bundle requires a newer base image, so **always upgrade the Grasp server before switching to a newer sandbox image**.
- Sandboxes must reach `server.mcp_advertise` from inside for runtime bundles, configuration packages, artifacts, and MCP callbacks; the gateway data channel does not replace this route.

## Data channel {#data-plane}

SSH, session, and IDE services carry their own authentication and can connect directly when networks are routable. When Grasp runs outside the vendor's private network, the adapter gateway can implement the optional **authenticated v2 channel**:

- `GET /api/v2/info` advertises protocol support, ports, profiles, and capabilities;
- `GET /api/v2/sandboxes/{nativeID}/connect/{guestPort}` upgrades to `grasp-tcp-v1` to multiplex all sandbox services;
- intermediate reverse proxies must forward WebSocket upgrades and permit long-lived connections;
- CDP and noVNC remain private, with browsers always authenticating through Grasp sessions.

See the [data channel protocol](https://github.com/cocofhu/grasp/blob/main/sandbox-gateway/gateway/docs/API.md#authenticated-tcp-transport-v2).

## Register multiple gateways in Grasp {#named-connections}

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

- New sandboxes route to `default_gateway` (or `GRASP_SANDBOX_DEFAULT_GATEWAY`); existing sandboxes stay pinned to their original gateway without automatic workspace migration.
- Each gateway `id` is embedded in sandbox IDs as a permanent routing key—never rename or repoint it while sandboxes still reference it.
- Named connections default to `gateway` transport; API keys remain strictly server-side and never leak into browser URLs or sandbox environments.
- Restart Grasp after updating named gateways or the default route.

## Verify the deployment {#verify}

```bash
grasp doctor --run-demo
```

This command checks gateway health, creates a sandbox through Grasp's standard runtime-injection path, verifies artifact isolation, and cleans up. Follow up with a live session to verify the terminal, agent round trip, browser IDE, app preview, and post-delete cleanup—plus the v2 data channel on private networks.
