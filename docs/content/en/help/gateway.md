---
title: Connect a Gateway
navTitle: Gateway and previews
description: Configure Gateway pools, backend drivers, and preview exposure policies, and diagnose sandbox startup issues.
section: deploy
order: 30
keywords: [gateway, preview, Gateway, Runtime, subdomain, E2B, healthcheck, sandbox]
---

## Connect a Gateway {#connect}

Build Server, Gateway and the Runtime bundle from one revision. In `sandbox.pools`, give each pool a unique `id`, an HTTP(S) origin in `control_url` and a separate credential via `api_key_env`. HTTPS verifies the host against system roots or the private PEM bundle in that pool’s `ca_file`. Set `sandbox.default_pool` for multiple pools. It applies only to new allocations without an explicit pool. Existing projects retain their binding.

On Gateway set `SBGW_CONTROL_ADDR`, `SBGW_POOL_ID`, a unique `SBGW_API_KEYS` secret of at least 32 bytes, `SBGW_RUNNER_ADDR` and `SBGW_RUNNER_URL=wss://pool.example.com/runner`.

On a fresh installation, Gateway records a verification value in PostgreSQL for the pool ID, signing key, driver and resource target. It checks this value on every restart, even for an empty pool. Kubernetes checks the API endpoint, namespace name and live namespace UID. E2B and AGS check the API origin, dialect, credential fingerprint and sandbox traffic destination. Earlier digests that included Server origins are incompatible.

Scaling Server does not change the registration URL or the number of connections.

## Multiple gateway replicas {#replicas}

Use one shared Kubernetes namespace or E2B provider per replicated pool. Docker requires a single Gateway per database with `SBGW_CONTROL_ADDR=127.0.0.1:8090` and no `SBGW_STATE_KEY`.

Set `SBGW_REDIS_URL` on all Gateways. Local Docker Compose supplies Redis over a private Unix socket. A reconnect keeps the launch binding and gets a fresh connection ID. The current Gateway renews its 30-second lease every 10 seconds. Old connections cannot renew or release a replacement. A new registration can take ownership immediately, even before the old lease expires. Readiness and new stream admission fail if Redis is unavailable.

Set `SBGW_CONTROL_ADDR=:8090` and `control_url: http://gateway:8090`. For Kubernetes and E2B replicas, assign a unique `SBGW_REPLICA_ID` such as `a` or `b` and set the same `SBGW_REPLICA_ORIGINS=a=https://gw-a.internal,b=https://gw-b.internal` on each Gateway. Route each private HTTPS origin directly to its named control listener with a system-trusted certificate. Preserve HTTP/1.1 Upgrade and disable retries. Leave both settings unset for a single replica.

Any configured replica can report Runner availability and accept stream requests. The ingress can forward once. The holder checks the pool, instance, launch binding and connection before dispatch. A stale connection requires relocation. A lost acknowledgement leaves the outcome unknown and triggers no replay.

When a Gateway drains or becomes unreachable, the Runner retries the same pool URL. A different replica in that pool may accept it. The retry window starts at 250 ms and doubles up to 15 seconds. Each retry waits for a random interval between 50% and 100% of that window. A connection lasting more than one minute resets the window.

After handoff, the old Gateway can forward fresh stream requests. Its existing sessions cannot submit new commands. Work already underway continues while the sandbox and Worker stay up. Reattach with the original turn operation ID. Reconnecting never resubmits the turn.

Set the same dedicated PostgreSQL database, Redis URL and state key on all replicas of a pool using `SBGW_DB_DSN`, `SBGW_REDIS_URL` and `SBGW_STATE_KEY`. Generate a key once per pool with `openssl rand -base64 32` and back it up separately. Even a single Kubernetes or E2B replica requires all three settings.

## Cloud drivers {#cloud}

Select one driver per pool. See [Docker](/en/help/deploy-docker/), [Kubernetes](/en/help/deploy-kubernetes/) or [E2B](/en/help/deploy-e2b/). Gateway manages provider credentials, images and capacity.

## Application previews {#preview}

Register a local application port using `set_preview`. Server connects to the running project through the Runtime link. To open a preview in its own origin, configure `preview.expose.subdomain.base_url`, wildcard DNS and HTTPS on a dedicated domain. Server checks each registration and serves the picker.

## Network {#network}

The sandbox Runner opens one outbound WSS connection to its pool Gateway. Forward `/runner` with authorization and identity headers to port 8093. Use `SBGW_BOOTSTRAP_URL` for short-lived downloads. Keep separately authorized MCP, artifact and reference routes available.

## Startup diagnostics {#diagnose}

Probe each Gateway on its private control port. During a drain, `/readyz` and new work return 503 while `/healthz` stays at 200 until in-flight requests finish or reach the 10-second deadline. Check `/api/health` on Server. If allocation works but a project cannot start, check its runtime bundle, TLS trust and access to the pool Gateway from inside the project. Restore the original pool credential and databases together.

Server can start with a single available pool. An offline pool leaves its existing projects bound and their live status unknown. Check the default pool first if new allocations fail. Server never silently moves a project to another pool.
