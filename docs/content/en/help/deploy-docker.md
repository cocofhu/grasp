---
title: Deploy with Docker
navTitle: Docker deployment
description: Run Grasp and the Docker sandbox gateway with Compose on a single Linux host, covering configuration, startup, networking, and verification.
section: deploy
order: 16
keywords: [Docker, Compose, compose.release.yaml, docker.sock, DinD, host network, deployment, gateway, production.env]
---

![Generate the Gateway certificate and start the verified Compose stack. Each Runner connects to Gateway port 18443. Check the terminal, files, agent, IDE, preview and desktop in a session.](/assets/help/video/deploy-docker-en.mp4)

The Docker driver is designed for a single Linux host: Grasp and the sandbox gateway run side by side while sandboxes run as containers on the host's Docker Engine. For a local trial, [Quick start](/en/guide/quick-start/) is sufficient; follow the steps below for a shared or production deployment.

## Before you start {#before}

> Use an empty PostgreSQL data directory and dedicated sandbox resources. Compose initializes both databases on first start. See [Backup and restore](/en/help/storage/#backup).

- A Linux amd64 host with Git, Docker Engine, and Compose v2 installed, plus an operator account with Docker socket access.
- A domain name, a TLS reverse proxy, and persistent disk storage with adequate capacity.
- Server serves the web app and API on 8080. Gateway accepts WSS registrations from its Runners on 18443.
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
openssl rand -hex 32       # GRASP_GATEWAY_SECRET
openssl rand -base64 32    # GRASP_SECRETS_KEY
```

Create `$grasp_deploy_dir/production.env`, replace all placeholder values, and lock permissions with `chmod 600`:

```dotenv
GRASP_IMAGE=ghcr.io/cocofhu/grasp:5.2.0
SANDBOX_GATEWAY_IMAGE=ghcr.io/cocofhu/sandbox-gateway:5.2.0
SANDBOX_IMAGE=ghcr.io/cocofhu/universal-sandbox:5.2.0
GRASP_PORT=8080
SBGW_RUNNER_PORT=18443
GRASP_GATEWAY_SECRET=REPLACE_WITH_GENERATED_GATEWAY_SECRET
GRASP_STORAGE_S3_BUCKET=grasp
GRASP_STORAGE_S3_ACCESS_KEY_ID=REPLACE_WITH_ACCESS_KEY
GRASP_STORAGE_S3_SECRET_ACCESS_KEY=REPLACE_WITH_SECRET_KEY
GRASP_STORAGE_S3_REGION=us-east-1
GRASP_SECRETS_KEY=REPLACE_WITH_GENERATED_BASE64_KEY
GRASP_TRUSTED_PROXIES=127.0.0.1,::1
GRASP_PUBLIC_ADVERTISE=https://grasp.example.com
GRASP_MCP_ADVERTISE=http://10.20.30.10:8080
```

Create the S3 bucket first. Mount the SSH private keys named `sandbox` and `gateway` from `.localdata/secrets/`. Every controller must use the same keys.

- Pull all three images from the same verified release, and pin them by digest in production.
- Set `GRASP_TRUSTED_PROXIES` to the reverse proxy IP addresses or CIDRs that connect to Grasp (the example fits a local loopback proxy). Without it, all proxied users share one login rate-limit bucket; see [Login rate limits](/en/help/security/#rate-limit).
- The `.env` file only supplies Compose substitution variables—it is not injected automatically into containers. The bundled override (`compose.production.yaml`) forwards the variables above explicitly; add extra settings under service `environment` or mount a config file.
- The sandbox image is passed only to the gateway. Sandbox CPU and memory are uncapped by default; set `docker.resources.default/max` in the gateway YAML and leave Grasp's memory override at `0` to enforce caps.

## 2. Network and ingress {#network}

| Setting | Requirement |
| --- | --- |
| `GRASP_PUBLIC_ADVERTISE` | Browser-facing URL for Grasp, including scheme and any non-default port |
| `GRASP_MCP_ADVERTISE` | Grasp endpoint reachable from the sandbox for independently authorized MCP, artifact and reference requests |
| Server → Gateway | `http://127.0.0.1:8090` |
| Runner → Gateway | `wss://host.docker.internal:18443/runner` · `SBGW_RUNNER_PORT` |
| Sandbox → Gateway | `http://host.docker.internal:8091/bootstrap/…` with a short-lived download grant |
| Gateway → Server | Private batch reader at `http://127.0.0.1:8092` |
| Sandbox → internal network | Container DNS, Docker routes, host forwarding, and target service ACLs must all permit traffic |

Configure the reverse proxy to terminate HTTPS and forward to port `8080`, preserving the original `Host` header with port (for example `proxy_set_header Host $http_host` in Nginx), forwarding WebSocket upgrades, and setting long-lived timeouts. Previews serve under `/preview/...`, so no separate preview domain is required. Restrict host port `8080` via firewall to the reverse proxy and sandbox callbacks, and never expose the Docker socket, gateway, CDP, or noVNC publicly.

## 3. Validate, pull, and start {#start}

From the repository root, run every command with the same Compose flags:

Compose starts PostgreSQL 16 on `127.0.0.1:15432` and creates two databases. Keep `postgres.env` with the installation. Initialization only runs on an empty data directory.

```bash
bash deploy/postgres/credentials.sh "$grasp_deploy_dir/postgres.env"
grasp_compose=(docker compose --project-name grasp \
  --env-file "$grasp_deploy_dir/production.env" --env-file "$grasp_deploy_dir/postgres.env" \
  -f compose.release.yaml -f "$grasp_deploy_dir/compose.production.yaml")
"${grasp_compose[@]}" config --quiet
bash scripts/runner-tls.sh .localdata/runner-tls
"${grasp_compose[@]}" pull
docker pull ghcr.io/cocofhu/universal-sandbox:5.2.0
"${grasp_compose[@]}" up -d
"${grasp_compose[@]}" ps
curl --fail --silent http://127.0.0.1:8080/api/health
"${grasp_compose[@]}" exec -T gateway curl -q -fsS --noproxy '*' http://127.0.0.1:8090/readyz
```

Once healthy, issue a one-time installation code and create the first administrator on the web login page:

```bash
"${grasp_compose[@]}" exec -T grasp /app/grasp-server setup-code
```

The code expires after 30 minutes. `config --quiet` validates syntax without printing expanded secrets. Persistent data stays under `.localdata` in the repository root. Do not run `./start.sh` against this stack afterwards because it omits the production override.

## 4. Verify the deployment {#verify}

Use the matching Gateway image with curl installed. Compose checks `/readyz` to confirm the Gateway can accept new work. During a drain, `/readyz` returns 503 while `/healthz` still returns 200. Sign in to Grasp, configure model and Git credentials, start a test session, and verify each path:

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
| Gateway | `GRASP_GATEWAY_SECRET`, `SBGW_RUNNER_PORT`, `tls.crt` |
| Concurrent logins return `429` | `GRASP_TRUSTED_PROXIES` and the proxy client IP header |
| Container exits repeatedly or runtime download fails | Gateway and sandbox logs; DNS, routing, and TLS from sandbox to `SBGW_BOOTSTRAP_URL` and Gateway to `SBGW_BOOTSTRAP_SOURCE` |
| UI loads, but terminal, IDE, or noVNC drops | Reverse proxy WebSocket upgrade, timeouts, and `Host` forwarding |
| Blank preview | App accepts connections on `127.0.0.1`, port is registered, front-end uses relative asset paths |

## Data, upgrades, and recovery {#data}

| Content | Location |
| --- | --- |
| Grasp and Gateway databases | `.localdata/postgres/`, databases `grasp` and `grasp_gateway` |
| Application files | S3 installation prefix, or `.localdata/object-store/` for the bundled MinIO service |
| Database credentials | `postgres.env` outside the repository |
| Secrets and deploy config | `production.env` and the override outside the repository |
| Uncommitted files in a sandbox | Sandbox container writable layer (**not** inside `.localdata`) |

Pause new tasks and writes, then back up the databases, S3 objects, SSH keys and deployment configuration and record the current image digests. Stopping or reclaiming a sandbox can remove its container. Push important changes to Git or download them separately. Deploy this release from a new working directory with an empty `.localdata` to preserve the previous installation. Recreate containers after changing environment variables because `restart` does not reload them. See [Storage and backups](/en/help/storage/).

See the repository's full [Docker deployment guide](https://github.com/cocofhu/grasp/blob/main/sandbox-gateway/deploy/docker/README.md).
