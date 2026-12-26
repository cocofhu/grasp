---
title: Connect public cloud sandboxes
navTitle: Public cloud sandboxes
description: Connect a cloud sandbox provider using an E2B-compatible service or a Gateway driver, then verify Runner registration.
section: deploy
order: 19
keywords: [AGS, E2B, Gateway, Runner, default_pool]
---

![Set a private control URL and key for the cloud pool, check Runner registration and verify creation, session traffic and cleanup.](/assets/help/video/deploy-cloud-en.mp4)

Grasp manages cloud sandboxes through a Gateway for each resource pool.

| Target service | Integration path |
| --- | --- |
| E2B Cloud or an E2B-compatible service | Use the built-in E2B driver; see [E2B deployment](/en/help/deploy-e2b/) |
| Tencent Cloud Agent Sandbox (AGS) | Use the E2B driver with `e2b.dialect: tencent-ags` and publish images as sandbox tools; see [Connect Tencent Cloud Agent Sandbox](/en/help/deploy-ags/) |
| Another cloud API | Implement a driver in the Gateway to translate lifecycle operations into provider requests. |

## Driver contract {#contract}

Keep provider credentials in the Gateway. Persist the provider resource ID so that a restart can reconcile creation, inspection, logs, pause, resume and deletion. See the [Gateway contract](https://github.com/cocofhu/grasp/blob/main/GATEWAY.md).

## Runtime bootstrap {#runtime}

Use a matching Server, Gateway and Runtime bundle. The image starts `/grasp-bootstrap.sh`. Use the pool for bootstrap downloads and separate callbacks for MCP and artifacts.

## Data plane {#data-plane}

The sandbox Runner opens one outbound WSS connection to its pool Gateway. Forward `/runner` with authorization and identity headers to port 8093. Use `SBGW_BOOTSTRAP_URL` for short-lived downloads. Keep separately authorized MCP, artifact and reference routes available.

## Register resource pools {#named-connections}

```yaml
sandbox:
  pools:
    - id: docker-v1
      control_url: http://127.0.0.1:8090
      api_key_env: DOCKER_GATEWAY_SECRET
    - id: cloud-v1
      control_url: https://cloud-gateway.example.com
      ca_file: /run/grasp/cloud-ca.pem
      api_key_env: CLOUD_GATEWAY_SECRET
  default_pool: cloud-v1
```

Set the matching environment variables on the Server. Set the private listener in `SBGW_CONTROL_ADDR`, the pool ID in `SBGW_POOL_ID` and the matching secret in `SBGW_API_KEYS` on each Gateway. Changing the default affects new allocations. Existing sandboxes remain bound to their original pool.

## Verification {#verify}

Check that `GET /readyz` returns 200 on the private control listener of each Gateway. Start a project, send a message, open the terminal and IDE, then restart the Gateway and confirm the project still opens.
