---
title: Deploy with E2B
navTitle: E2B deployment
description: Build an E2B template from a pinned image, configure the E2B gateway on the same host as Grasp, and handle internal networking, pause and resume, and acceptance. Also covers Tencent Cloud Agent Sandbox.
section: deploy
order: 18
keywords: [E2B, Embed, AGS, Tencent Cloud, template, prepare-template, templateID, compose.e2b.yaml, pause, resume, snapshot, ALLOW_SANDBOX_INTERNAL_CIDRS, deployment]
---

![Animation: the gateway YAML points at E2B and lists templates by name. A template is built from an @sha256-pinned image, a temporary probe guest checks dependencies and space, and compose.e2b.yaml starts the stack. Grasp and the gateway share host networking and guest ports become host loopback ports. Finally create, pause and resume, and every connection are checked.](/assets/help/video/deploy-e2b-en.mp4)

The E2B driver connects to E2B Cloud, self-hosted E2B / Embed, and Tencent Cloud Agent Sandbox (AGS, see [below](#ags)). Unlike Docker and Kubernetes, its sandboxes can **pause and resume with memory**, and idle reclaim applies only to E2B. Full end-to-end acceptance targets self-hosted E2B / Embed; with Cloud, run the same product checks below.

## Deployment boundary {#boundary}

- A Linux amd64 host, with templates of the same architecture.
- Grasp and the gateway **must share one host's network** (`network_mode: host`). The gateway maps each guest's SSH, session, IDE, CDP, noVNC and app ports to host `127.0.0.1` ports, so they can't be split across machines.
- The E2B API key and guest access credentials stay in the gateway. Browsers reach previews only through Grasp's `/preview/...`.
- The guest callback entry to Grasp forwards only `/mcp/`, `/sandbox-inject/` and `GET /embed-api/origin/<runID>`, never `/api/` or the UI. Configure the user-facing and callback addresses separately.
- The gateway control plane listens on loopback only. Never expose E2B admin ports, relays, CDP or dynamic ports to the internet.

## 1. Build a template from a pinned image {#template}

The template comes from the Grasp environment OCI image, pinned with `@sha256:`. It holds only system packages, Agent CLIs, SSH, code-server, Chromium and the bootstrap; Grasp's runtime logic is sent by the server at creation, so logic updates don't need a new template.

Run from the repository root. The API key comes from the environment, never the command line or output. Self-hosted setups also set `E2B_API_URL` and `E2B_SANDBOX_URL`.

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
| `--image` | An immutable OCI image reference |
| `--alias` | The name E2B uses to manage the build; use a new version each time so other deployments aren't changed |
| `--name` | The template's name in this gateway, also the `profile` in Grasp named connections |
| `--minimum-workspace-gib` | Free space `/root/workspace` must have at creation; not a disk quota |

After building, the tool starts a **probe guest** from the returned `templateID`, with no public ingress or egress and a 300-second expiry. It checks CPU, memory, the bootstrap digest, `IMAGE_LEVEL`, every CLI and the actual free space, then deletes the guest. A successful result includes `gatewayTemplates` ready to copy. Add `--dry-run` to validate the plan only.

For a desktop image, build another template from the desktop image digest with `--desktop` (at least 4 CPU, 8192 MiB, 30 GiB), and select it with `profile: desktop` in a named connection.

Tencent Cloud Agent Sandbox (AGS) skips the build above and uses sandbox tools instead; see [Tencent Cloud Agent Sandbox](#ags).

## 2. Configure and start {#start}

Put `gatewayTemplates` under `e2b.templates` in the gateway YAML:

```yaml
driver: e2b
e2b:
  apiURL: https://api.e2b.example.com
  sandboxURL: https://sandbox.e2b.example.com
  stateDir: /data/e2b
  templates:
    standard:
      templateID: replace-with-resolved-template-id
      cpuCores: 2
      memoryMB: 3072
      diskGi: 20
```

| Field | Self-hosted E2B / Embed | E2B Cloud |
| --- | --- | --- |
| `e2b.apiURL` | Your control API address | Set `https://api.e2b.app` explicitly |
| `e2b.sandboxURL` | Your sandbox traffic proxy | Usually empty |
| `e2b.apiKey` | A key from your deployment | Your cloud key |

A single template becomes the default; with several, set `defaultTemplate`. Grasp sets no `image` and `sandbox_memory_mb: 0`, so resources follow the selected template.

Keep a protected env file outside the repository, for example `/absolute/private/grasp-e2b.env`:

```dotenv
GRASP_CONFIG=/absolute/private/grasp.yaml
E2B_GATEWAY_CONFIG=/absolute/private/gateway.e2b.yaml
E2B_API_KEY=replace-with-provider-key
SANDBOX_GATEWAY_API_KEY=replace-with-shared-gateway-key
GRASP_SECRETS_KEY=replace-with-stable-encryption-key
GRASP_PUBLIC_ADVERTISE=https://grasp.example.com
GRASP_MCP_ADVERTISE=https://grasp.example.com
```

`E2B_API_KEY` lets the gateway call E2B; `SANDBOX_GATEWAY_API_KEY` is shared between Grasp and the gateway. Don't mix them up.

```bash
docker compose --env-file /absolute/private/grasp-e2b.env -f compose.e2b.yaml config --quiet
docker compose --env-file /absolute/private/grasp-e2b.env -f compose.e2b.yaml up -d --build
```

Once Grasp is ready, issue an installation code with the same env file and use it on the web page to create the first admin:

```bash
docker compose --env-file /absolute/private/grasp-e2b.env -f compose.e2b.yaml exec -T server /app/grasp-server setup-code
```

A fresh deployment uses empty volumes, and the gateway takes E2B resource ownership from its own database. The gateway listens on `127.0.0.1:8899` and Grasp on 8080 by default.

## 3. Internal network access {#internal-network}

Guest egress rules are separate from the host: the host reaching internal Git, a model service or the Grasp callback doesn't mean the guest can. E2B blocks `10.0.0.0/8`, `172.16.0.0/12` and `192.168.0.0/16` by default.

Supported self-hosted versions accept exceptions in **the E2B orchestrator's process environment**. This isn't part of the gateway YAML, Grasp config or guest environment:

```yaml
services:
  orchestrator:
    environment:
      ALLOW_SANDBOX_INTERNAL_CIDRS: "10.20.30.10/32,10.20.30.11/32"
```

- Exceptions apply to every sandbox on the node. Use `/32` for each target and keep existing entries. With internal DNS, allow the DNS servers too.
- Recreate the orchestrator container to apply (`docker compose up -d --no-deps orchestrator`); `restart` doesn't load new environment. Plan a maintenance window.
- Verify from **inside a guest** with `getent` and `curl`, judging by the target's HTTP or TLS response.
- E2B Cloud networking is managed by the provider and can't be set this way.

## 4. Pause, resume and reclaim {#lifecycle}

- Idle reclaim and the manual "Stop environment" use the same save path. `sandbox.idle_ttl_minutes` (default 360) applies only to E2B.
- With `solo_backup.keep: 1`, the official pause (with memory) is used and resume reconnects the same guest; with `keep > 1`, named memory snapshots are created and the latest N kept.
- Ten minutes after a model turn, Grasp compacts memory inside the guest and returns free memory to the host without stopping the guest.
- Memory snapshots don't include network connections: terminals, model requests and Agent control connections are rebuilt after resume.
- The gateway's data volume holds guest resume credentials (directory 0700, files 0600). Back it up as credentials and never delete it with `docker compose down -v`.

See [Sandbox lifecycle](/en/help/sandbox-lifecycle/) for details.

## 5. Acceptance {#verify}

The template probe is not a run check. Create a session through Grasp on the target provider and test:

- creating a guest, and resuming the same guest after a pause;
- SSH and files, Agent and MCP round trip;
- IDE, app preview, CDP and noVNC.

The provider showing running is not a pass on its own.


## Tencent Cloud Agent Sandbox (AGS) {#ags}

AGS exposes E2B-compatible APIs and uses the same E2B gateway driver. Starting the stack, pause and resume, and acceptance match the steps above; only template preparation and the gateway settings differ. The internal-network setting above applies only to self-hosted E2B.

1. **Prepare the image.** AGS runs the image directly, so it must contain envd. Build `sandbox-gateway/deploy/e2b/ags.Dockerfile` on top of the pinned environment image to add Tencent's envd, push it to TCR Enterprise or CCR Personal in the same region, and note the digest printed by the push.
2. **Publish a sandbox tool.** `prepare-ags-template.py` precaches the image and checks the digest, creates the sandbox tool, then starts a probe guest to check dependencies, the envd version and free space. Tencent Cloud API credentials and the AGS API key come from the environment.

   ```bash
   python3 -m venv /tmp/grasp-ags-builder
   /tmp/grasp-ags-builder/bin/python -m pip install -r sandbox-gateway/deploy/e2b/requirements-ags.txt
   /tmp/grasp-ags-builder/bin/python sandbox-gateway/deploy/e2b/prepare-ags-template.py \
     --image "<registry>/<image>:<tag>@sha256:<digest>" \
     --registry-type enterprise \
     --role-arn "qcs::cam::uin/<owner UIN>:roleName/<role>" \
     --tool-name grasp-standard-v1 \
     --name standard --cpu-count 4 --memory-mb 8192 \
     --output /tmp/grasp-ags-template.json
   ```

3. **Configure the gateway.** Copy `gatewayE2B` and `gatewayTemplates` from the result into the gateway YAML. `templateID` is the sandbox tool ID:

   ```yaml
   driver: e2b
   e2b:
     dialect: tencent-ags
     apiURL: https://api.ap-guangzhou.tencentags.com
     stateDir: /data/e2b
     templates:
       standard: {templateID: sdt-xxxxxxxx, cpuCores: 4, memoryMB: 8192, diskGi: 19}
   ```

Requirements and limits:

- The pull role uses the "Agent Runtime" carrier and needs `QcloudTCRReadOnlyAccess`, even for CCR Personal. The operator account needs `cam:PassRole` on that role.
- Disks top out at 20 GiB with about 19.6 GiB usable, so `diskGi` can be at most 19. Desktop templates add `--desktop` and need at least 10 GiB of workspace on AGS (30 GiB on E2B).
- Leave `sandboxURL` empty to use the sandbox domain AGS returns. The network mode is public.
- Every new image tag is precached again: about 4 minutes for the standard image and 6 for the desktop image. Use a new `--tool-name` per release and keep the previous sandbox tool for rollback.

Tested on AGS: create, pause and resume, SSH, IDE, app preview, CDP, noVNC, and the desktop and Blender MCP. Inner Docker, multiple snapshots and VPC networking are not yet accepted.

The full guide is the repository's [E2B deployment guide](https://github.com/cocofhu/grasp/blob/main/sandbox-gateway/deploy/e2b/README.md).
