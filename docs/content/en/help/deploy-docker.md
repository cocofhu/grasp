---
title: Deploy with Docker
navTitle: Docker deployment
description: Run Grasp and the Docker sandbox gateway with Compose on a single Linux host, covering configuration, startup, networking, and verification.
section: deploy
order: 16
keywords: [Docker, Compose, compose.release.yaml, docker.sock, DinD, host network, deployment, gateway, production.env]
---

![Animation: production.env is written outside the repo, one set of Compose arguments validates, pulls and starts the stack, and the health checks pass. Grasp and the Docker gateway share host networking and the gateway creates sandbox containers through docker.sock. Finally the terminal, files, agent round trip, IDE, preview and noVNC are checked one by one.](/assets/help/video/deploy-docker-en.mp4)

The Docker driver is designed for a single Linux host: Grasp and the sandbox gateway run side by side while sandboxes run as containers on the host's Docker Engine. For a local trial, [Quick start](/en/guide/quick-start/) is sufficient; follow the steps below for a shared or production deployment.

## Before you start {#before}

> **Before upgrading from 5.1**, stop all Grasp instances. Back up the database and files together and test the restore before starting 5.2. The first start cancels unfinished legacy runs and deletes old approvals, node conversations and visitor records. See the [upgrade and rollback guide](https://github.com/cocofhu/grasp/blob/main/docs/dev/workflow-session-upgrade.md).

- A Linux amd64 host with Git, Docker Engine, and Compose v2 installed, plus an operator account with Docker socket access.
- A domain name, a TLS reverse proxy, and persistent disk storage with adequate capacity.
- Grasp and the gateway use `network_mode: host`, so default ports `8080` and `8899` must be available.
- The gateway mounts `/var/run/docker.sock`, and sandboxes run `privileged` to support Docker-in-Docker. Because Docker socket access grants host-root equivalence, run only trusted workloads on this host.

## 1. Prepare the deployment config {#config}

Keep production configuration files outside the Git repository:

```bash
grasp_deploy_dir="$HOME/.config/grasp-deploy"
install -d -m 700 "$grasp_deploy_dir"
cp sandbox-gateway/deploy/docker/compose.production.example.yaml \
  "$grasp_deploy_dir/compose.production.yaml"
umask 077
```

On first install, generate the gateway API key and credential master key. Never rotate `GRASP_SECRETS_KEY` once set, or existing encrypted credentials will become unreadable:

```bash
openssl rand -hex 32       # SANDBOX_GATEWAY_API_KEY
openssl rand -base64 32    # GRASP_SECRETS_KEY
```

Create `$grasp_deploy_dir/production.env`, replace all placeholder values, and lock permissions with `chmod 600`:

```dotenv
GRASP_IMAGE=ghcr.io/cocofhu/grasp:5.2.0
SANDBOX_GATEWAY_IMAGE=ghcr.io/cocofhu/sandbox-gateway:5.2.0
SANDBOX_IMAGE=ghcr.io/cocofhu/universal-sandbox:5.2.0
GRASP_PORT=8080
GRASP_GATEWAY_PORT=8899
SANDBOX_GATEWAY_API_KEY=REPLACE_WITH_GENERATED_GATEWAY_KEY
GRASP_SECRETS_KEY=REPLACE_WITH_GENERATED_BASE64_KEY
GRASP_TRUSTED_PROXIES=127.0.0.1,::1
GRASP_PUBLIC_ADVERTISE=https://grasp.example.com
GRASP_MCP_ADVERTISE=http://10.20.30.10:8080
```

- Pull all three images from the same verified release, and pin them by digest in production.
- Set `GRASP_TRUSTED_PROXIES` to the reverse proxy IP addresses or CIDRs that connect to Grasp (the example fits a local loopback proxy). Without it, all proxied users share one login rate-limit bucket; see [Login rate limits](/en/help/security/#rate-limit).
- The `.env` file only supplies Compose substitution variables—it is not injected automatically into containers. The bundled override (`compose.production.yaml`) forwards the variables above explicitly; add extra settings under service `environment` or mount a config file.
- The sandbox image is passed only to the gateway. Sandbox CPU and memory are uncapped by default; set `docker.resources.default/max` in the gateway YAML and leave Grasp's memory override at `0` to enforce caps.

## 2. Network and ingress {#network}

| Setting | Requirement |
| --- | --- |
| `GRASP_PUBLIC_ADVERTISE` | Browser-facing URL for Grasp, including scheme and any non-default port |
| `GRASP_MCP_ADVERTISE` | Grasp address reachable **from inside sandboxes** for runtime downloads, MCP calls, and callbacks; `127.0.0.1` inside a container refers to the container itself |
| Grasp → gateway | Local `http://127.0.0.1:8899` with matching API keys |
| Sandbox → internal network | Container DNS, Docker routes, host forwarding, and target service ACLs must all permit traffic |

Configure the reverse proxy to terminate HTTPS and forward to port `8080`, preserving the original `Host` header with port (for example `proxy_set_header Host $http_host` in Nginx), forwarding WebSocket upgrades, and setting long-lived timeouts. Previews serve under `/preview/...`, so no separate preview domain is required. Restrict host port `8080` via firewall to the reverse proxy and sandbox callbacks, and never expose the Docker socket, gateway, CDP, or noVNC publicly.

## 3. Validate, pull, and start {#start}

From the repository root, run every command with the same Compose flags:

```bash
grasp_compose=(docker compose --project-name grasp \
  --env-file "$grasp_deploy_dir/production.env" \
  -f compose.release.yaml -f "$grasp_deploy_dir/compose.production.yaml")
"${grasp_compose[@]}" config --quiet
"${grasp_compose[@]}" pull
docker pull ghcr.io/cocofhu/universal-sandbox:5.2.0
"${grasp_compose[@]}" up -d
"${grasp_compose[@]}" ps
curl --fail --silent http://127.0.0.1:8080/api/health
curl --fail --silent http://127.0.0.1:8899/healthz
```

Once healthy, issue a one-time installation code and create the first administrator on the web login page:

```bash
"${grasp_compose[@]}" exec -T grasp /app/grasp-server setup-code
```

The code expires after 30 minutes. A fresh deployment requires an empty database and clean app/gateway data volumes. `config --quiet` validates syntax without printing expanded secrets. Persistent data stays under `.localdata` in the repository root. Do not run `./start.sh` against this stack afterwards because it omits the production override.

## 4. Verify the deployment {#verify}

Health endpoints only confirm that processes respond. Sign in to Grasp, configure model and Git credentials, start a test session, and verify each path:

- a sandbox provisions cleanly, terminal commands succeed, and workspace files persist across stop/restore;
- the agent and MCP round trip succeeds;
- the browser IDE (HTTP and WebSocket), registered app preview, and noVNC desktop all open cleanly.

Verify internal network targets from inside the sandbox terminal:

```bash
getent hosts git.internal.example.com
curl --connect-timeout 5 --max-time 15 -I https://git.internal.example.com
```

| Symptom | Check first |
| --- | --- |
| Gateway returns `401` | API keys on both sides, `gateway` transport setting |
| Concurrent logins return `429` | `GRASP_TRUSTED_PROXIES` and the proxy client IP header |
| Container exits repeatedly or runtime download fails | Gateway and sandbox logs; DNS, routing, and TLS from sandbox to `GRASP_MCP_ADVERTISE` |
| UI loads, but terminal, IDE, or noVNC drops | Reverse proxy WebSocket upgrade, timeouts, and `Host` forwarding |
| Blank preview | App binds to `0.0.0.0`, port is registered, front-end uses relative asset paths |

## Data, upgrades, and recovery {#data}

| Content | Location |
| --- | --- |
| Grasp database (including accounts) | `.localdata/db/` |
| Attachments and app data | `.localdata/app-data/` |
| Gateway sandbox inventory | `.localdata/gateway/` |
| Secrets and deploy config | `production.env` and the override outside the repository |
| Uncommitted files in a sandbox | Sandbox container writable layer (**not** inside `.localdata`) |

To back up, pause new tasks and writes, then back up all three data directories together with the deployment config. Because Grasp stop and reclaim operations can remove containers, never treat UI Stop as a backup—commit changes to Git or download files separately. Before upgrading, take a full backup and record current image digests, then run the same `pull` and `up -d` commands. Added environment variables require recreating containers; `restart` does not reload them. See [Storage and backups](/en/help/storage/) for details.

See the repository's full [Docker deployment guide](https://github.com/cocofhu/grasp/blob/main/sandbox-gateway/deploy/docker/README.md).
