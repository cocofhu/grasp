---
title: Connect Tencent Cloud Agent Sandbox
navTitle: Tencent Cloud AGS
description: Run Grasp sandboxes on Tencent Cloud Agent Sandbox (AGS) — prepare the registry and permissions, publish a sandbox tool, configure the E2B gateway, then verify and troubleshoot.
section: deploy
order: 18.5
keywords: [Tencent Cloud, Agent Sandbox, AGS, Agent Runtime, TCR, CCR, CAM, sandbox tool, prepare-ags-template, tencent-ags, envd]
---

![Animation: the gateway YAML keeps the E2B driver and sets dialect: tencent-ags, the regional apiURL and the sandbox tool ID. On the build host, ags.Dockerfile adds envd and the image is pushed; prepare-ags-template.py precaches it, creates the sandbox tool and probes it. Grasp and the gateway share a host, and the gateway calls the AGS control API with its API key and reaches sandboxes over the 8081 relay. Finally create, pause and resume, and every connection are checked.](/assets/help/video/deploy-ags-en.mp4)

Tencent Cloud Agent Sandbox (AGS, part of the Agent Runtime product) exposes an E2B-compatible control API and private traffic channel. Grasp connects to it with the existing E2B gateway driver; set `e2b.dialect: tencent-ags` in the gateway configuration and no separate adapter gateway is needed. Sandboxes can still **pause and resume with memory**, and idle reclaim follows the E2B rules.

This chapter walks through one complete setup:

1. Prepare Tencent Cloud resources: an image registry, a pull role and account permissions.
2. Build and push an image that contains envd.
3. Publish the image as an AGS sandbox tool with the preparation tool.
4. Configure and start the gateway and Grasp.
5. Verify the deployment.

The deployment boundary (Grasp and the gateway on one host, credentials kept in the gateway, and so on) is the same as in [E2B deployment](/en/help/deploy-e2b/#boundary) and isn't repeated here.

## Differences from standard E2B {#differences}

| Aspect | Standard E2B | Tencent Cloud AGS |
| --- | --- | --- |
| Template | E2B builds a template from the image with its SDK | A sandbox tool runs the image directly, so the image must contain envd |
| `templateID` | The template ID returned by E2B | The sandbox tool ID, such as `sdt-xxxxxxxx` |
| Preparation tool | `prepare-template.py` | `prepare-ags-template.py` |
| Gateway settings | `apiURL`, plus `sandboxURL` when self-hosted | `dialect: tencent-ags`, the regional `apiURL`, `sandboxURL` left empty |
| Disk | Set by the template | Only 1, 5, 10 or 20 GiB; 20 GiB leaves about 19.6 GiB usable |
| Desktop workspace minimum | 30 GiB | 10 GiB |
| Internal network access | Self-hosted setups can add exceptions in the orchestrator | This chapter covers public mode only; sandboxes reach the Grasp callback over the internet |

Under `tencent-ags` the gateway adapts in two places. AGS always reports envd version `0.2.10`, whatever envd actually runs in the image, so that value is no longer a gate (sandbox identity, token and ownership checks are unchanged). Bootstrap processes also start with an explicit root working directory, so AGS's `/workspace` default doesn't matter. The preparation tool checks the real envd version in its probe instead.

## Before you start {#prerequisites}

| Item | Requirement |
| --- | --- |
| Region | Pick one AGS region, such as `ap-guangzhou`. The registry, precache and sandbox tools all live there |
| Registry | **TCR Enterprise** in the same region (recommended for production) or **CCR Personal** (fine for trials) |
| Build host | Linux amd64 with Docker and Python 3, ideally in the same Tencent Cloud region. The full image is about 4 GB, and cross-border pushes can take over 10 minutes |
| Runtime host | Same as [E2B deployment](/en/help/deploy-e2b/#boundary): Linux amd64, Docker Compose, Grasp and the gateway on one host |
| Callback address | An **HTTPS address reachable from the internet** that sandboxes use for the Grasp callback entry (`GRASP_MCP_ADVERTISE`) |

### 1. CAM role for image pulls {#role}

AGS assumes this role to pull images from your private registry.

1. In the Tencent Cloud CAM console, open Roles and choose Create Role.
2. Choose "Tencent Cloud product service" as the carrier, then **Agent Runtime**. When creating it through the API or Terraform, the trusted principal is the service `ags.cloud.tencent.com`.
3. Attach the preset policy **`QcloudTCRReadOnlyAccess`**. CCR Personal needs it too: with only `QcloudCCRReadOnlyAccess`, sandbox tool creation fails with `AuthFailure.Registry`.
4. Name the role, for example `grasp-ags-pull`, and note its RoleArn: `qcs::cam::uin/<owner UIN>:roleName/grasp-ags-pull`.

For finer-grained access, follow the minimum-permission example in [Tencent Cloud's documentation](https://cloud.tencent.com/document/product/1814/129691) and scope it to your repositories.

### 2. Permissions for the publishing account {#permissions}

The sub-account that runs the preparation tool needs the following, and can be limited to your release tool-name prefix:

| Service | Actions |
| --- | --- |
| AGS | `CreatePreCacheImageTask`, `DescribePreCacheImageTask`, `CreateSandboxTool`, `DescribeSandboxToolList`; add `DeleteSandboxTool` and `DeletePreCacheImage` to retire old releases |
| CAM | `cam:PassRole` on the role above |
| Registry | Push access (a CI account is enough) |

Example custom policy for `cam:PassRole`:

```json
{
  "version": "2.0",
  "statement": [
    {"effect": "allow", "action": ["cam:PassRole"],
     "resource": ["qcs::cam::uin/<owner UIN>:roleName/grasp-ags-pull"]}
  ]
}
```

### 3. Credentials {#credentials}

The setup uses two separate credentials. Pass both through the environment only, never on the command line, in configuration files or in the repository:

| Credential | Source | Used by |
| --- | --- | --- |
| Tencent Cloud API key (`TENCENTCLOUD_SECRET_ID` / `TENCENTCLOUD_SECRET_KEY`, plus `TENCENTCLOUD_SESSION_TOKEN` for STS temporary credentials) | The publishing account's API key or temporary credentials | Preparation tool: precache and sandbox tool creation |
| AGS API key | API Key management in the AGS console, or the `CreateAPIKey` API | The preparation tool's probe (`E2B_API_KEY`) and the running gateway |

## Step 1: Build and push the image {#image}

AGS runs the image directly, so it must contain envd. The repository's `ags.Dockerfile` adds [Tencent's modified envd](https://cloud.tencent.com/document/product/1814/137275) `v0.5.14` to a pinned Grasp environment image and writes the same login environment that E2B templates get; nothing else changes.

From the repository root:

```bash
export SANDBOX_OCI_IMAGE=ghcr.io/cocofhu/universal-sandbox@sha256:<environment image digest>
export AGS_IMAGE_TAG=<registry>/<namespace>/grasp-ags:<version>

docker build --platform=linux/amd64 \
  -f sandbox-gateway/deploy/e2b/ags.Dockerfile \
  --build-arg BASE_IMAGE="$SANDBOX_OCI_IMAGE" \
  -t "$AGS_IMAGE_TAG" sandbox-gateway/deploy/e2b
docker push "$AGS_IMAGE_TAG"
```

Note the `digest: sha256:…` on the last line of the `docker push` output; the next step needs it. The environment image must be pinned with `@sha256:`. For a desktop template, use the digest of `universal-sandbox:<version>-desktop` instead.

## Step 2: Publish the sandbox tool {#publish}

```bash
python3 -m venv /tmp/grasp-ags-builder
/tmp/grasp-ags-builder/bin/python -m pip install -r sandbox-gateway/deploy/e2b/requirements-ags.txt

# Set TENCENTCLOUD_SECRET_ID, TENCENTCLOUD_SECRET_KEY and E2B_API_KEY (the AGS API key) first.
/tmp/grasp-ags-builder/bin/python sandbox-gateway/deploy/e2b/prepare-ags-template.py \
  --image "$AGS_IMAGE_TAG@sha256:<digest from the push>" \
  --registry-type enterprise \
  --role-arn "qcs::cam::uin/<owner UIN>:roleName/grasp-ags-pull" \
  --region ap-guangzhou \
  --tool-name grasp-standard-v1 \
  --name standard \
  --cpu-count 4 --memory-mb 8192 \
  --output /tmp/grasp-ags-template.json
```

| Flag | Meaning |
| --- | --- |
| `--image` | `repository:tag@sha256:digest`. The full reference goes to AGS, which rejects both precache and tool creation if the tag now points elsewhere |
| `--registry-type` | `enterprise` (TCR Enterprise) or `personal` (CCR Personal) |
| `--role-arn` | The pull role from the previous section |
| `--tool-name` | A new sandbox tool name; bump the version on every release, such as `grasp-standard-v2` |
| `--name` | The template name in the gateway, also the `profile` in Grasp named connections |
| `--cpu-count` / `--memory-mb` | Sandbox size; memory must be a multiple of 1024 |
| `--storage-gib` | Disk tier, default 20; one of 1, 5, 10 or 20 |
| `--minimum-workspace-gib` | Free space `/root/workspace` must have at creation; defaults to the disk tier minus 1 and must be below it |
| `--desktop` | The image is the desktop variant; also checks desktop dependencies and needs at least 4 CPU, 8192 MiB and 10 GiB of workspace, so only the 20 GiB tier works |
| `--dry-run` | Validate arguments only, without contacting Tencent Cloud |

The tool runs three stages in order:

1. **Precache the image** with the full `tag@digest` reference. If the tag now points at a different image, the platform rejects it; the tool also checks the precached digest.
2. **Create the sandbox tool** with the same `tag@digest` reference: start command `/usr/bin/envd`, a `/health` probe, ports 49983 (envd) and 8081 (gateway relay), public networking. It waits for `ACTIVE` and checks the digest again.
3. **Probe**: start a temporary sandbox from the tool with no public ingress or egress and a 5-minute expiry, check the bootstrap, `IMAGE_LEVEL`, every Agent CLI, the envd version (0.3.0 or later) and the actual free space, then delete it.

Measured times: about 4 minutes to precache the standard image and 6 for the desktop image; tool creation and the probe take a few seconds each. Re-running with the same tag reuses the existing precache.

On success the JSON output includes two ready-to-use blocks:

```json
{
  "status": "passed",
  "envdVersion": "0.5.14",
  "workspaceAvailableBytes": 21052461056,
  "gatewayE2B": {"dialect": "tencent-ags", "apiURL": "https://api.ap-guangzhou.tencentags.com"},
  "gatewayTemplates": {"standard": {"templateID": "sdt-xxxxxxxx", "cpuCores": 4, "memoryMB": 8192, "diskGi": 19}}
}
```

On failure, `stage` shows where it stopped (`precache`, `tool`, `probe` or `cleanup`) and `message` explains why; when the sandbox tool fails, `toolStatusReason` carries Tencent Cloud's error code. If the `tool` or `probe` stage fails (the tool never becomes `ACTIVE`, the wait times out, the digest differs, or the probe fails), the sandbox tool is kept and `toolID` is reported for investigation; delete it in the AGS console when you're done.

A sandbox tool pins the image digest when it is created. In testing, re-pushing the same tag with a different image did not change what new sandboxes from that tool ran. Still use a new tag for every release and turn on tag immutability in TCR Enterprise, so versions stay easy to trace.

Publish the desktop template separately:

```bash
/tmp/grasp-ags-builder/bin/python sandbox-gateway/deploy/e2b/prepare-ags-template.py \
  --image "$AGS_DESKTOP_IMAGE_TAG@sha256:<digest>" \
  --registry-type enterprise --role-arn "qcs::cam::uin/<owner UIN>:roleName/grasp-ags-pull" \
  --tool-name grasp-desktop-v1 --name desktop --desktop \
  --cpu-count 4 --memory-mb 8192 --minimum-workspace-gib 10 \
  --output /tmp/grasp-ags-desktop.json
```

## Step 3: Configure the gateway and Grasp {#configure}

Copy `gatewayE2B` and `gatewayTemplates` into the gateway YAML (start from `sandbox-gateway/deploy/e2b/gateway.example.yaml` and keep it outside the repository):

```yaml
driver: e2b
e2b:
  dialect: tencent-ags
  apiURL: https://api.ap-guangzhou.tencentags.com
  stateDir: /data/e2b
  defaultTemplate: standard
  templates:
    standard: {templateID: sdt-xxxxxxxx, cpuCores: 4, memoryMB: 8192, diskGi: 19}
    desktop:  {templateID: sdt-yyyyyyyy, cpuCores: 4, memoryMB: 8192, diskGi: 10}
```

Leave `sandboxURL` out; the gateway uses the domain AGS returns for each sandbox. With a single template, `defaultTemplate` can be omitted.

Keep the environment file outside the repository with restricted permissions, for example `/absolute/private/grasp-ags.env`:

```dotenv
GRASP_CONFIG=/absolute/private/grasp.yaml
E2B_GATEWAY_CONFIG=/absolute/private/gateway.ags.yaml
E2B_API_KEY=<AGS API key>
SANDBOX_GATEWAY_API_KEY=<key shared by Grasp and the gateway>
GRASP_SECRETS_KEY=<stable encryption key>
GRASP_PUBLIC_ADVERTISE=https://grasp.example.com
GRASP_MCP_ADVERTISE=https://grasp-callback.example.com
```

- `E2B_API_KEY` is the AGS API key; the gateway uses it to call AGS.
- `GRASP_MCP_ADVERTISE` must be an HTTPS address AGS sandboxes can reach from the internet. It only needs to forward `/mcp/`, `/sandbox-inject/` and `GET /embed-api/origin/<runID>`; see the [E2B deployment boundary](/en/help/deploy-e2b/#boundary).
- Instead of putting `dialect` and `apiURL` in the YAML, you can set `E2B_DIALECT=tencent-ags` and `E2B_API_URL=https://api.ap-guangzhou.tencentags.com` in the environment file. When both are set, the environment wins.

Start the stack and issue a setup code:

```bash
docker compose --env-file /absolute/private/grasp-ags.env -f compose.e2b.yaml config --quiet
docker compose --env-file /absolute/private/grasp-ags.env -f compose.e2b.yaml up -d --build
docker compose --env-file /absolute/private/grasp-ags.env -f compose.e2b.yaml exec -T server /app/grasp-server setup-code
```

Use the setup code in the web UI to create the first administrator. To use the desktop template, set `profile: desktop` in a Grasp named connection.

## Step 4: Verify {#verify}

The template probe doesn't replace a real run. Create a Solo session in Grasp and confirm each item:

- The session starts, and the agent reads and writes `/root/workspace` and finishes a turn.
- The terminal, browser IDE (code-server) and app preview work, and the agent's MCP calls reach Grasp.
- After Stop environment, reopening the session resumes the same sandbox with files and background processes intact.
- With the SSH gateway enabled, a local IDE can connect; see [Local IDE](/en/help/local-ide/).
- On the desktop template, the desktop is visible, the desktop MCP can take screenshots and launch apps, and the Blender MCP can edit the scene.
- After deleting the session, the matching sandbox instance is gone from the AGS console.

This repository has been tested with the gateway code in the Guangzhou region: create and ready in about 10–13 seconds, pause in about 10 seconds, resume in about 1–4 seconds, with SSH, IDE, preview, CDP, noVNC, the desktop MCP and the Blender MCP all working and processes and scenes kept across resume. Not yet accepted on AGS: Docker inside the sandbox, multiple snapshots (`solo_backup.keep > 1`) and VPC networking.

## Releases and rollback {#release}

- To upgrade the environment image, build a new tag (never overwrite an existing one), publish it with a new `--tool-name`, replace `templateID` in the gateway YAML with the new tool ID, and restart the gateway.
- Keep the previous sandbox tool. To roll back, change `templateID` back; existing sandboxes are unaffected.
- For gradual rollout, register the old and new template names in one gateway or run a separate gateway, and shift traffic with the named connection's `profile` or `default_gateway`.
- For multiple regions, precache and create tools in each region and run one gateway per region with its own `apiURL` and `stateDir`.
- Delete unused tools and precaches in the AGS console; the platform refuses to delete precaches still referenced by sandboxes.

Billing covers AGS CPU and memory run time plus storage; paused sandboxes, precache and the registry are billed separately. See [Tencent Cloud billing](https://cloud.tencent.com/document/product/1814/133249).

## Troubleshooting {#troubleshooting}

| Symptom | Cause and fix |
| --- | --- |
| `toolStatusReason` is `AuthFailure.Registry` | The pull role lacks `QcloudTCRReadOnlyAccess`, or its carrier isn't Agent Runtime |
| `CreateSandboxTool was rejected` with `UnauthorizedOperation` | The publishing account lacks the AGS actions or `cam:PassRole` |
| `does not resolve to the supplied digest`, or `the precached image digest differs from the pinned --image digest` | The tag was pushed with a different image. Confirm the digest or use a new tag |
| Sandbox tool `FAILED` with `DependencyUnavailable` | The platform couldn't pull the image, usually from a third-party registry or a network glitch. Confirm the registry is in the same region and retry |
| `private dependency/capacity probe failed` | The image isn't a Grasp environment image, or its envd, CLIs or bootstrap don't match this code version. Rebuild from the environment image for your Grasp version |
| Not enough free space | `--minimum-workspace-gib` exceeds what the disk tier provides; the 20 GiB tier allows at most 19 |
| Bootstrap fails or waits until it times out after a session is created | Under `tencent-ags` the gateway can't see the real envd version and relies on the preparation tool's probe. Make sure the sandbox tool was published with `prepare-ags-template.py`: a hand-made tool, or an image with an older envd, fails only at this point |
| Gateway log shows `unsupported envd version` | The gateway configuration is missing `dialect: tencent-ags`, or the gateway is too old |
| Gateway log shows `cwd '/workspace' does not exist` | The gateway is too old; upgrade to a version that supports `tencent-ags` |
| A new session hangs while downloading the runtime | Sandboxes can't reach `GRASP_MCP_ADVERTISE`. Make sure it's an internet-reachable HTTPS address that exposes only the callback paths |

See the [gateway configuration index](/en/help/gateway-reference/#e2b) for every setting, and the repository's full [E2B deployment guide](https://github.com/cocofhu/grasp/blob/main/sandbox-gateway/deploy/e2b/README.md).
