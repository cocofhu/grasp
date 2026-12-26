---
title: Connect public cloud sandboxes
navTitle: Public cloud sandboxes
description: Connect a cloud sandbox provider using an E2B-compatible service or a Runner driver, then verify Runtime connectivity.
section: deploy
order: 19
keywords: [AGS, E2B, Runner, Runtime, default_runner]
---

Grasp manages cloud sandboxes through a Runner for each resource pool.

| Target service | Integration path |
| --- | --- |
| E2B Cloud or an E2B-compatible service | Use the built-in E2B driver; see [E2B deployment](/en/help/deploy-e2b/) |
| Tencent Cloud Agent Sandbox (AGS) | Use the E2B driver with `e2b.dialect: tencent-ags` and publish images as sandbox tools; see [Connect Tencent Cloud Agent Sandbox](/en/help/deploy-ags/) |
| Another cloud API | Implement a driver in the Runner to translate lifecycle operations into provider requests. |

## Driver contract {#contract}

Keep provider credentials in the Runner. Persist the provider resource ID so that a restart can reconcile creation, inspection, logs, pause, resume and deletion. See the [Runner contract](https://github.com/cocofhu/grasp/blob/main/GATEWAY.md).

## Runtime bootstrap {#runtime}

Use a matching Server, Runner and Runtime bundle. The image starts `/grasp-bootstrap.sh`. Allow the sandbox to reach `server.mcp_advertise` for bootstrap downloads, MCP and artifacts.

## Data plane {#data-plane}

The Runtime must reach the HTTPS origins in `GRASP_RUNNER_SERVERS`. Allow WebSocket upgrades on `/_grasp/runtime` during startup. The Runtime handles the session, IDE, SSH, desktop and application streams without publishing sandbox ports.

## Register resource pools {#named-connections}

```yaml
sandbox:
  runners:
    - id: docker-v1
      control_url: http://127.0.0.1:8090
      api_key_env: DOCKER_RUNNER_SECRET
    - id: cloud-v1
      control_url: https://cloud-gateway.example.com
      ca_file: /run/grasp/cloud-ca.pem
      api_key_env: CLOUD_RUNNER_SECRET
  default_runner: cloud-v1
```

Set the matching environment variables on the Server. Set the private listener in `SBGW_CONTROL_ADDR`, the pool ID in `GRASP_RUNNER_ID` and the matching secret in `SBGW_API_KEYS` on each Runner. Changing the default affects new allocations. Existing sandboxes remain bound to their original pool.

## Verification {#verify}

Check that `GET /readyz` returns 200 on the private control listener of each Runner. Start a project, send a message, open the terminal and IDE, then restart the Runner and confirm the project still opens.
