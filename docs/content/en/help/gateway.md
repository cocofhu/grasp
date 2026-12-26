---
title: Connect a Runner
navTitle: Runner and previews
description: Configure Runner pools, backend drivers, and preview exposure policies, and diagnose sandbox startup issues.
section: deploy
order: 30
keywords: [gateway, preview, Runner, Runtime, subdomain, E2B, healthcheck, sandbox]
---

## Connect a Runner {#connect}

Build Grasp Server, Runner and the Runtime bundle from one revision. Give each pool a stable ID in `sandbox.runners` and an independent secret via `api_key_env`. The default pool is `local` using `GRASP_RUNNER_SECRET`. When there is more than one pool, set `sandbox.default_runner`. Existing allocations keep their pool.

On Runner, set `GRASP_RUNNER_ID`, the same secret as `SBGW_API_KEYS` and a comma-separated list of HTTPS origins in `GRASP_RUNNER_SERVERS`, one per Server replica. Both Runner and the projects need access to these origins. Use one random secret of at least 32 bytes per pool. Start with dedicated storage.

On a fresh installation, Gateway records a verification value in PostgreSQL for the pool ID, signing key, driver and resource target. It checks this value on every restart, even for an empty pool. Kubernetes checks the API endpoint, namespace name and live namespace UID. E2B and AGS check the API origin, dialect, credential fingerprint and sandbox traffic destination. Earlier digests that included Server origins are incompatible.

Adding, removing, reordering or replacing Server origins preserves the pool identity. Gateway leaves existing recovery records intact on restart. New, cold-recreated and reinstalled sandboxes receive the current origins. Keep the original origins reachable while running sandboxes still use them.

## Multiple gateway replicas {#replicas}

Use one shared Kubernetes namespace or E2B provider per replicated pool. Docker supports a single outbound Runner per database. Leave `SBGW_CONTROL_ADDR` and `SBGW_REDIS_URL` unset for Docker.

Place the replicas of one pool behind an internal Service. Set `SBGW_CONTROL_ADDR=:8090` on each Gateway and `GRASP_GATEWAY_ADDR=gateway:8090` on Server. Restrict access to that port to Server. The Runtime in each sandbox still connects to Grasp Server over WSS.

Set the same dedicated PostgreSQL database, Redis URL and state key on all replicas of a pool using `SBGW_DB_DSN`, `SBGW_REDIS_URL` and `SBGW_STATE_KEY`. Generate a key once per pool with `openssl rand -base64 32` and back it up separately. Even a single E2B replica requires all three settings.

## Cloud drivers {#cloud}

Select one driver per pool. See [Docker](/en/help/deploy-docker/), [Kubernetes](/en/help/deploy-kubernetes/) or [E2B](/en/help/deploy-e2b/). Runner manages provider credentials, images and capacity.

## Application previews {#preview}

Register a local application port using `set_preview`. Server connects to the running project through the Runtime link. To open a preview in its own origin, configure `preview.expose.subdomain.base_url`, wildcard DNS and HTTPS on a dedicated domain. Server checks each registration and serves the picker.

## Network {#network}

Allow WebSocket upgrades at `/_grasp/runner` and `/_grasp/runtime` before application readiness. The first connection handles lifecycle and the second carries named project services. Preserve authorization and machine headers. The project must also reach `server.mcp_advertise` for bundles and tools.

## Startup diagnostics {#diagnose}

Run `sandbox-gateway -healthcheck` in the Runner service. Check `/api/health` on Server. If allocation works but a project cannot start, check its runtime bundle, TLS trust and access to Server from inside the project. Restore the original pool credential and databases together.

Server can start with a single available pool. An offline pool leaves its existing projects bound and their live status unknown. Check the default pool first if new allocations fail. Server never silently moves a project to another pool.
