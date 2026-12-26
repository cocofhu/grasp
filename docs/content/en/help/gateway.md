---
title: Connect a Runner
navTitle: Runner and previews
description: Configure Runner pools, backend drivers, and preview exposure policies, and diagnose sandbox startup issues.
section: deploy
order: 30
keywords: [gateway, preview, Runner, Runtime, subdomain, E2B, healthcheck, sandbox]
---

## Connect a Runner {#connect}

Build Server, Gateway and the Runtime bundle from one revision. In `sandbox.runners`, give each pool a unique `id`, an HTTP(S) origin in `control_url` and a separate credential via `api_key_env`. HTTPS verifies the host against system roots or the private PEM bundle in that pool’s `ca_file`. Set `sandbox.default_runner` for multiple pools. It applies only to new allocations without an explicit pool. Existing projects retain their binding.

On Runner, set the private HTTP listener in `SBGW_CONTROL_ADDR`, the pool ID in `GRASP_RUNNER_ID`, the same secret as `SBGW_API_KEYS` and a comma-separated list of HTTPS origins in `GRASP_RUNNER_SERVERS`, one per Server replica. The projects need access to these origins. Use one random secret of at least 32 bytes per pool. Start with dedicated storage.

On a fresh installation, Gateway records a verification value in PostgreSQL for the pool ID, signing key, driver and resource target. It checks this value on every restart, even for an empty pool. Kubernetes checks the API endpoint, namespace name and live namespace UID. E2B and AGS check the API origin, dialect, credential fingerprint and sandbox traffic destination. Earlier digests that included Server origins are incompatible.

Adding, removing, reordering or replacing Server origins preserves the pool identity. Gateway leaves existing recovery records intact on restart. New, cold-recreated and reinstalled sandboxes receive the current origins. Keep the original origins reachable while running sandboxes still use them.

## Multiple gateway replicas {#replicas}

Use one shared Kubernetes namespace or E2B provider per replicated pool. Docker requires a single Gateway per database with `SBGW_CONTROL_ADDR=127.0.0.1:8090` and no Redis.

Place replicas of the same pool behind an internal Service. Set `SBGW_CONTROL_ADDR=:8090` on each replica and `control_url: http://gateway:8090` in that pool on Server. Restrict the Service to Server. Use HTTPS across trust boundaries.

Set the same dedicated PostgreSQL database, Redis URL and state key on all replicas of a pool using `SBGW_DB_DSN`, `SBGW_REDIS_URL` and `SBGW_STATE_KEY`. Generate a key once per pool with `openssl rand -base64 32` and back it up separately. Even a single Kubernetes or E2B replica requires all three settings.

## Cloud drivers {#cloud}

Select one driver per pool. See [Docker](/en/help/deploy-docker/), [Kubernetes](/en/help/deploy-kubernetes/) or [E2B](/en/help/deploy-e2b/). Runner manages provider credentials, images and capacity.

## Application previews {#preview}

Register a local application port using `set_preview`. Server connects to the running project through the Runtime link. To open a preview in its own origin, configure `preview.expose.subdomain.base_url`, wildcard DNS and HTTPS on a dedicated domain. Server checks each registration and serves the picker.

## Network {#network}

Server calls each private Gateway over HTTP(S). Forward WebSocket upgrades at `/_grasp/runtime` to Server with authorization and identity headers. The project must also reach `server.mcp_advertise` for bundles and tools.

## Startup diagnostics {#diagnose}

Probe each Runner on its private control port. During a drain, `/readyz` and new work return 503 while `/healthz` stays at 200 until in-flight requests finish or reach the 10-second deadline. Check `/api/health` on Server. If allocation works but a project cannot start, check its runtime bundle, TLS trust and access to Server from inside the project. Restore the original pool credential and databases together.

Server can start with a single available pool. An offline pool leaves its existing projects bound and their live status unknown. Check the default pool first if new allocations fail. Server never silently moves a project to another pool.
