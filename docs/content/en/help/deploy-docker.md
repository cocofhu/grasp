---
title: Deploy with Docker
navTitle: Docker deployment
description: Run Grasp and the Docker gateway with Compose on one Linux host, from configuration and startup to networking and acceptance.
section: deploy
order: 16
keywords: [Docker, Compose, compose.release.yaml, docker.sock, DinD, host network, deployment, gateway, production.env]
---

![Animation: production.env is written outside the repo, one set of Compose arguments validates, pulls and starts the stack, and the health checks pass. Grasp and the Docker gateway share host networking and the gateway creates sandbox containers through docker.sock. Finally the terminal, files, Agent round trip, IDE, preview and noVNC are checked one by one.](/assets/help/video/deploy-docker-en.mp4)

The Docker driver suits a single Linux host: Grasp and the gateway run side by side, and sandboxes are containers on the host's Docker. For a local trial, [Quick start](/en/guide/quick-start/) is enough; these are the full steps for a shared or production deployment.

## Before you start {#before}

- A Linux amd64 host with Git, Docker Engine and Compose v2, and an account that can use the Docker socket.
- A domain, a TLS reverse proxy, and a persistent disk with enough space.
- Grasp and the gateway use `network_mode: host`, so ports 8080 and 8899 must be free.
- The gateway mounts `/var/run/docker.sock`, and sandboxes run privileged with Docker in Docker. Docker socket access equals host admin rights, so run only trusted workloads on this host.

## 1. Prepare the deploy config {#config}

Keep the real configuration outside the repository:

```bash
grasp_deploy_dir="$HOME/.config/grasp-deploy"
install -d -m 700 "$grasp_deploy_dir"
cp sandbox-gateway/deploy/docker/compose.production.example.yaml \
  "$grasp_deploy_dir/compose.production.yaml"
umask 077
```

On first install, generate the gateway key and the encryption key. Never change `GRASP_SECRETS_KEY` once set; changing it makes saved credentials unreadable.

```bash
openssl rand -hex 32       # SANDBOX_GATEWAY_API_KEY
openssl rand -base64 32    # GRASP_SECRETS_KEY
```

Write `$grasp_deploy_dir/production.env`, replace every placeholder, then `chmod 600` it:

```dotenv
GRASP_IMAGE=ghcr.io/cocofhu/grasp:4.0.4
SANDBOX_GATEWAY_IMAGE=ghcr.io/cocofhu/sandbox-gateway:4.0.4
SANDBOX_IMAGE=ghcr.io/cocofhu/universal-sandbox:4.0.4
GRASP_PORT=8080
GRASP_GATEWAY_PORT=8899
SANDBOX_GATEWAY_API_KEY=REPLACE_WITH_GENERATED_GATEWAY_KEY
GRASP_SECRETS_KEY=REPLACE_WITH_GENERATED_BASE64_KEY
GRASP_TRUSTED_PROXIES=127.0.0.1,::1
GRASP_PUBLIC_ADVERTISE=https://grasp.example.com
GRASP_MCP_ADVERTISE=http://10.20.30.10:8080
```

- Use the three images from one accepted release, pinned to digests in production.
- Set `GRASP_TRUSTED_PROXIES` to the reverse proxy IPs or ranges that actually connect to Grasp; the example fits a proxy forwarding over loopback. Without it, everyone behind the proxy shares one login allowance, see [Login rate limits](/en/help/security/#rate-limit).
- The env file only feeds Compose variables; it doesn't reach containers by itself. The bundled override forwards the variables above explicitly. Add other settings to the service `environment` or mount a config file.
- The sandbox image goes only to the gateway. Sandbox CPU and memory are unlimited by default; to limit them, set `docker.resources.default/max` in the gateway YAML and keep Grasp's memory override at `0`.

## 2. Network and ingress {#network}

| Setting | Requirement |
| --- | --- |
| `GRASP_PUBLIC_ADVERTISE` | The address browsers use for Grasp, with scheme and any non-default port |
| `GRASP_MCP_ADVERTISE` | A Grasp address reachable **from inside the sandbox**, for runtime downloads, MCP, model and Git callbacks. `127.0.0.1` inside a container is the container itself |
| Grasp → gateway | `http://127.0.0.1:8899` on the same host, with matching keys |
| Sandbox → internal network | Container DNS, Docker network routes, host forwarding and the target's ACL must all allow it |

The reverse proxy serves HTTPS and forwards to 8080, keeping the original Host with port (for example nginx `proxy_set_header Host $http_host`) and WebSocket upgrades, with long-connection timeouts. Previews use `/preview/...`, so no separate preview domain is needed. Use the host firewall so 8080 accepts only the reverse proxy and sandbox callbacks, and never expose the Docker socket, gateway, CDP or noVNC.

## 3. Validate, pull and start {#start}

From the repository root, use one set of Compose arguments for everything:

```bash
grasp_compose=(docker compose --project-name grasp \
  --env-file "$grasp_deploy_dir/production.env" \
  -f compose.release.yaml -f "$grasp_deploy_dir/compose.production.yaml")
"${grasp_compose[@]}" config --quiet
"${grasp_compose[@]}" pull
docker pull ghcr.io/cocofhu/universal-sandbox:4.0.4
"${grasp_compose[@]}" up -d
"${grasp_compose[@]}" ps
curl --fail --silent http://127.0.0.1:8080/api/health
curl --fail --silent http://127.0.0.1:8899/healthz
```

Once the services are ready, issue an installation code and enter it with a username and password on the web page to create the first admin:

```bash
"${grasp_compose[@]}" exec -T grasp /app/grasp-server setup-code
```

The code is valid for 30 minutes. A fresh instance needs an empty database and empty app and gateway volumes. `config --quiet` validates without printing expanded secrets. Data stays in `.localdata` at the repository root. Don't manage this stack with `./start.sh` afterwards, since it doesn't carry the override.

## 4. Acceptance {#verify}

Health checks only show the processes respond. Sign in to Grasp, configure model and Git credentials, create a test session and confirm:

- the sandbox starts, the terminal runs commands, and files persist across sessions;
- the Agent and MCP round trip works;
- IDE over HTTP and WebSocket, a registered app preview and the noVNC desktop all open.

Check internal targets from the sandbox terminal, for example:

```bash
getent hosts git.internal.example.com
curl --connect-timeout 5 --max-time 15 -I https://git.internal.example.com
```

| Symptom | Check first |
| --- | --- |
| Gateway returns 401 | API keys on both sides, `gateway` transport |
| Concurrent logins return 429 | `GRASP_TRUSTED_PROXIES` and the client IP header the proxy sets |
| Container keeps exiting, runtime download fails | Gateway and sandbox logs; DNS, routes and TLS from the sandbox to `GRASP_MCP_ADVERTISE` |
| UI works, terminal, IDE or noVNC drops | Reverse proxy WebSocket, timeouts and Host |
| Blank preview | App listens on `0.0.0.0`, port registered, page uses relative paths |

## Data, upgrades and recovery {#data}

| Content | Location |
| --- | --- |
| Grasp database (including accounts) | `.localdata/db/` |
| Attachments and app data | `.localdata/app-data/` |
| Gateway sandbox inventory | `.localdata/gateway/` |
| Secrets and deploy settings | `production.env` and the override, outside the repo |
| Uncommitted files in a sandbox | The sandbox container's writable layer, **not** in `.localdata` |

To back up, stop new tasks and pause writes, then back up the three data directories and the deploy config together. Grasp's stop and reclaim may destroy containers, so the UI's stop is not a backup; save sandbox files through Git or download. To upgrade, keep a backup and the old image digests, then run the same `pull` and `up -d`. New environment variables need a container rebuild; `restart` doesn't load them. See [Storage and backups](/en/help/storage/) for details.

The full guide is the repository's [Docker deployment guide](https://github.com/cocofhu/grasp/blob/main/sandbox-gateway/deploy/docker/README.md).
