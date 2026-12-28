---
title: Deploy with E2B
navTitle: E2B deployment
description: Build a pinned E2B template, configure Gateway control and Runner registration, configure internal network access and verify pause and resume.
section: deploy
order: 18
keywords: [E2B, Embed, AGS, Tencent Cloud, template, prepare-template, templateID, compose.e2b.yaml, pause, resume, snapshot, ALLOW_SANDBOX_INTERNAL_CIDRS, deployment]
---

![Build an E2B template and separate the bootstrap download and Runner registration routes. Test pause and resume in a session.](/assets/help/video/deploy-e2b-en.mp4)

The E2B driver supports E2B Cloud, self-hosted E2B / Embed, and [Tencent Cloud Agent Sandbox](/en/help/deploy-ags/). E2B can pause and resume sandboxes with their memory intact. Automatic idle reclaim applies only to E2B. Verify the complete workflow on your target provider.

## Deployment boundary {#boundary}

- A Linux amd64 host matching the template architecture.
- This Compose example uses host networking. Server calls the Gateway at `http://127.0.0.1:8090`.
- Forward WebSocket upgrades for `/runner` to the pool Gateway on port 8093. Preserve authorization and identity headers. Runners keep one outbound connection.
- Keep E2B credentials on Gateway. Clients connect through Grasp. Restrict the control port to Server. Guests need no published ports.
- Use `SBGW_BOOTSTRAP_URL` for the pool HTTPS origin. Forward only `/bootstrap/` to the Gateway download listener on port 8091. Restrict Server port 8092 and Gateway control port 8090 to private traffic.
- Set `GRASP_MCP_ADVERTISE` to one HTTPS origin reachable by the Runner. Proxy that hostname only to `GRASP_MCP_LISTEN` on 127.0.0.1:8094. Keep the browser, embed routes and bundle delivery on their own listeners.

## 1. Build a template from a pinned image {#template}

Build templates from the Grasp environment OCI image pinned by `@sha256:` digest. The template bundles only system packages, agent CLIs, SSH, code-server, Chromium, and the bootstrap script; Grasp sends its runtime logic at sandbox creation, so runtime updates do not require rebuilding templates.

Run from the repository root. Pass the API key via environment variables rather than command-line flags or output files; self-hosted deployments also set `E2B_API_URL` and `E2B_SANDBOX_URL`:

```bash
python3 -m venv /tmp/grasp-e2b-builder
/tmp/grasp-e2b-builder/bin/python -m pip install -r sandbox-gateway/deploy/e2b/requirements-build.txt
/tmp/grasp-e2b-builder/bin/python sandbox-gateway/deploy/e2b/prepare-template.py \
  --image "${SANDBOX_OCI_IMAGE:?Set an immutable OCI image with sha256 digest}" \
  --alias grasp-production-v1 \
  --name standard \
  --cpu-count 2 \
  --memory-mb 3072 \
  --minimum-workspace-gib 20 \
  --output /tmp/grasp-e2b-template.json
```

| Flag | Meaning |
| --- | --- |
| `--image` | Immutable OCI image reference pinned by digest |
| `--alias` | Build alias in E2B; use a new version each release so other deployments are unaffected |
| `--name` | Template key inside the gateway YAML, also used as `profile` in `sandbox.pools[]` |
| `--minimum-workspace-gib` | Minimum free space required in `/root/workspace` at creation (not a hard disk quota) |

After building, the script launches a **probe guest** from the returned `templateID` with public ingress/egress disabled and a 300-second expiry. It validates CPU, memory, bootstrap digest, `IMAGE_LEVEL`, every agent CLI, and actual free space before deleting the guest. A passing result emits a ready-to-copy `gatewayTemplates` block; pass `--dry-run` to validate arguments only.

For desktop sandboxes, build a second template from the desktop image digest with `--desktop` (at least `4` CPU, `8192` MiB RAM, `30` GiB free space), and reference it via `profile: desktop` in `sandbox.pools[]`.

Tencent Cloud Agent Sandbox (AGS) skips this template build and publishes sandbox tools instead; see [Connect Tencent Cloud Agent Sandbox](/en/help/deploy-ags/).

## 2. Configure and start {#start}

Copy `gatewayTemplates` under `e2b.templates` in the gateway YAML:

```yaml
driver: e2b
e2b:
  apiURL: https://api.e2b.example.com
  sandboxURL: https://sandbox.e2b.example.com
  templates:
    standard:
      templateID: replace-with-resolved-template-id
      cpuCores: 2
      memoryMB: 3072
      diskGi: 20
```

| Field | Self-hosted E2B / Embed | E2B Cloud |
| --- | --- | --- |
| `e2b.apiURL` | Your control API origin | Explicitly set `https://api.e2b.app` |
| `e2b.sandboxURL` | Your sandbox traffic proxy origin | Usually blank |
| `e2b.apiKey` | Key issued by your deployment | Your E2B Cloud key |

A single template becomes the default automatically; when configuring multiple templates, set `defaultTemplate`. Leave Grasp's `image` unset and `sandbox_memory_mb: 0` so compute resources follow the selected template.

Store a permission-restricted env file outside the repository (for example `/absolute/private/grasp-e2b.env`):

```dotenv
GRASP_CONFIG=/absolute/private/grasp.yaml
E2B_GATEWAY_CONFIG=/absolute/private/gateway.e2b.yaml
E2B_API_KEY=replace-with-provider-key
SBGW_REDIS_URL=redis://redis.example.internal:6379/0
SBGW_STATE_KEY=replace-with-base64-encoded-32-byte-key
GRASP_GATEWAY_SECRET=replace-with-random-32-byte-secret
SBGW_RUNNER_URL=wss://pool.example.com/runner
SBGW_BOOTSTRAP_URL=https://pool.example.com
GRASP_STORAGE_S3_BUCKET=grasp
GRASP_STORAGE_S3_ACCESS_KEY_ID=REPLACE_WITH_ACCESS_KEY
GRASP_STORAGE_S3_SECRET_ACCESS_KEY=REPLACE_WITH_SECRET_KEY
GRASP_STORAGE_S3_REGION=us-east-1
GRASP_SSH_SECRETS_DIR=/absolute/private/ssh
GRASP_SECRETS_KEY=replace-with-stable-encryption-key
GRASP_PUBLIC_ADVERTISE=https://grasp.example.com
GRASP_MCP_LISTEN=127.0.0.1:8094
GRASP_MCP_ADVERTISE=https://grasp-callback.example.com
```

Use a Redis instance reachable from the gateway. Generate a dedicated state key once per pool with `openssl rand -base64 32` and keep a separate backup. For multiple replicas, configure [private peer origins](gateway.md#replicas). Preserve the key, Redis URL and PostgreSQL database across replacements. Compose sets `SBGW_DB_DSN` for the gateway. Set it explicitly for a standalone deployment.

For two replicas on one host, set `SBGW_REPLICA_ID=a` and `SBGW_REPLICA_ORIGINS=a=https://gw-a.internal.example.com,b=https://gw-b.internal.example.com` in the env file. Add `--profile replicas` to all Compose commands below to enable `gateway-b` with ID `b`. Route the two private HTTPS origins to 8090 and 8190. Point the pool’s `control_url` at a private balancer in front of both listeners. Disable automatic retries and preserve authentication and upgrade headers. Route downloads to 8091 and 8191, and Runner connections to 8093 and 8193. For self-hosted E2B, both peers share the `E2B_API_URL` control origin and the `E2B_SANDBOX_URL` private traffic proxy.

Create the S3 bucket first. Mount the SSH private keys named `sandbox` and `gateway` from `GRASP_SSH_SECRETS_DIR`. Every controller must use the same keys.

Keep the two keys distinct: `E2B_API_KEY` authenticates the gateway to E2B, whereas `GRASP_GATEWAY_SECRET` is shared between Grasp and the gateway.

Compose creates the two databases on the `e2b-postgres` volume. Back up both databases and keep `postgres.env` private.

```bash
bash deploy/postgres/credentials.sh /absolute/private/postgres.env
docker compose --env-file /absolute/private/grasp-e2b.env --env-file /absolute/private/postgres.env -f compose.e2b.yaml config --quiet
docker compose --env-file /absolute/private/grasp-e2b.env --env-file /absolute/private/postgres.env -f compose.e2b.yaml up -d --build
docker compose --env-file /absolute/private/grasp-e2b.env --env-file /absolute/private/postgres.env -f compose.e2b.yaml exec -T gateway curl -q -fsS --noproxy '*' http://127.0.0.1:8090/readyz
```

Once Grasp is ready, issue an installation code using the same env file and create the initial admin on the web login page:

```bash
docker compose --env-file /absolute/private/grasp-e2b.env --env-file /absolute/private/postgres.env -f compose.e2b.yaml exec -T server /app/grasp-server setup-code
```

The health probe checks readiness on the local Gateway control listener. Verify Runner registration and traffic separately by creating a project and opening its terminal.

## 3. Internal network access {#internal-network}

Guest egress rules are enforced independently of the host: host reachability to internal Git, model endpoints, or Grasp callbacks does not grant guest access. E2B blocks `10.0.0.0/8`, `172.16.0.0/12`, and `192.168.0.0/16` by default.

On supported self-hosted versions, configure allowlist exceptions in the **E2B orchestrator process environment** (not in gateway YAML, Grasp config, or guest env):

```yaml
services:
  orchestrator:
    environment:
      ALLOW_SANDBOX_INTERNAL_CIDRS: "10.20.30.10/32,10.20.30.11/32"
```

- Exceptions apply to every sandbox on the node. Scope entries to `/32` per target while preserving existing entries; if you use internal DNS, allow the DNS servers as well.
- Recreate the orchestrator container to apply changes (`docker compose up -d --no-deps orchestrator`), since `restart` does not reload environment variables; schedule a maintenance window.
- Verify from **inside a guest** with `getent` and `curl`, confirming actual HTTP or TLS responses from each target.
- E2B Cloud networking is provider-managed and does not support this setting.

## 4. Pause, resume, and reclaim {#lifecycle}

- Idle reclaim and manual **Stop environment** follow the same save path; `sandbox.idle_ttl_minutes` (default `360`) applies only to E2B.
- With `sandbox_backup.keep: 1`, native memory pause is used and resume reconnects to the original guest; with `keep > 1`, named memory snapshots are created and the latest `N` are retained.
- Ten minutes after a model turn finishes, Grasp drops guest page cache and compacts memory to return free blocks to the host without stopping the guest.
- After resume, Runner reconnects to the pool Gateway. Reopen interrupted terminals or previews. Check the conversation before retrying a request.
- PostgreSQL stores encrypted guest resume credentials. Restoring them requires the original `SBGW_STATE_KEY`.

See [Sandbox lifecycle](/en/help/sandbox-lifecycle/) for complete behavior.

## 5. Verify the deployment {#verify}

The template probe does not replace live verification. Create a session in Grasp against the target provider and verify:

- guest creation succeeds, and pausing then resuming reconnects to the original guest;
- SSH, file I/O, and agent-to-MCP round trips succeed;
- browser IDE, app preview, CDP, and noVNC desktop all work.

The provider console showing `running` is not sufficient on its own.

## Tencent Cloud Agent Sandbox (AGS) {#ags}

AGS exposes E2B-compatible APIs and uses the same E2B gateway driver with `e2b.dialect: tencent-ags`. Instead of building E2B templates, add `envd` via `ags.Dockerfile` and run `prepare-ags-template.py` to precache the image, publish an AGS sandbox tool, and run the probe. Disk tiers max out at `20 GiB` (maximum `diskGi: 19`), and desktop templates require `10 GiB` of workspace free space.

For registry, CAM role, permission, publishing, configuration, verification, and troubleshooting steps, see [Connect Tencent Cloud Agent Sandbox](/en/help/deploy-ags/).

See the repository's full [E2B deployment guide](https://github.com/cocofhu/grasp/blob/main/sandbox-gateway/deploy/e2b/README.md).
