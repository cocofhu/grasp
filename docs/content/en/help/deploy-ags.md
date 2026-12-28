---
title: Connect Tencent Cloud Agent Sandbox
navTitle: Tencent Cloud AGS
description: Deploy and run Grasp sandboxes on Tencent Cloud Agent Sandbox (AGS)—prepare the registry and IAM permissions, publish a sandbox tool, configure the E2B gateway, and verify or troubleshoot the stack.
section: deploy
order: 18.5
keywords: [Tencent Cloud, Agent Sandbox, AGS, Agent Runtime, TCR, CCR, CAM, sandbox tool, prepare-ags-template, tencent-ags, envd]
---

![Configure and publish an AGS sandbox tool. Gateway calls AGS and the Runner connects to its pool over WSS. Verify a session, pause and resume.](/assets/help/video/deploy-ags-en.mp4)


Tencent Cloud Agent Sandbox (AGS, part of Agent Runtime) exposes an E2B-compatible control API and private management channel. Grasp connects to it using the built-in E2B gateway driver—simply set `e2b.dialect: tencent-ags` in the gateway YAML with no separate adapter gateway required. Sandboxes retain full **memory-preserving pause and resume** and follow standard E2B idle reclaim rules.

This guide covers the complete setup sequence:

1. Prepare Tencent Cloud prerequisites: image registry, pull role, and publishing sub-account permissions.
2. Build and push a sandbox image bundled with `envd`.
3. Publish the image as an AGS sandbox tool using the preparation utility.
4. Configure and start the gateway and Grasp.
5. Verify the deployment end to end.

Follow the [E2B deployment boundary](/en/help/deploy-e2b/#boundary). Grasp calls the Gateway control URL. The guest Runner connects to the pool Gateway over WSS. Keep provider credentials on Gateway.

## Differences from standard E2B {#differences}

| Aspect | Standard E2B | Tencent Cloud AGS |
| --- | --- | --- |
| Template | Built via E2B SDK from an OCI image | A sandbox tool runs the container image directly, so the image must include `envd` |
| `templateID` | Template ID returned by E2B | Sandbox tool ID, formatted as `sdt-xxxxxxxx` |
| Preparation tool | `prepare-template.py` | `prepare-ags-template.py` |
| Gateway config | `apiURL` (plus `sandboxURL` when self-hosted) | `dialect: tencent-ags`, regional `apiURL`, `sandboxURL` left blank |
| Disk tiers | Determined by template | Fixed `1`, `5`, `10`, or `20 GiB` tiers; `20 GiB` yields roughly `19.6 GiB` usable space |
| Desktop minimum workspace | `30 GiB` | `10 GiB` |
| Internal network access | Orchestrator CIDR exceptions when self-hosted | This guide covers public mode only; sandboxes reach the Grasp callback over the internet |

Under `tencent-ags`, the gateway adapts in two places: AGS always reports `envd` version `0.2.10` regardless of the binary inside the image, so the gateway skips that version gate (identity, token, and ownership checks remain enforced) while the preparation tool verifies the real `envd` version during its probe; and bootstrap commands explicitly start from `/` so AGS's default `/workspace` working directory does not interfere.

## Before you start {#prerequisites}

| Item | Requirement |
| --- | --- |
| Region | Choose one AGS region (such as `ap-guangzhou`); the registry, precache, and sandbox tools all live in that region |
| Registry | **TCR Enterprise** in the same region (recommended for production) or **CCR Personal** (for trials) |
| Build host | Linux amd64 with Docker and Python 3, ideally in the same Tencent Cloud region (full images are ~4 GB; cross-region pushes can exceed 10 minutes) |
| Runtime hosts | Linux amd64 and Docker Compose. AGS guests need the pool bootstrap and WSS endpoints. |
| Callback address | An **internet-reachable HTTPS address** for sandbox callbacks to Grasp (`GRASP_MCP_ADVERTISE`) |

### 1. CAM role for image pulls {#role}

AGS assumes this role when pulling images from your private registry:

1. In the Tencent Cloud CAM console, navigate to **Roles** and select **Create Role**.
2. Select **Tencent Cloud Service** as the trusted entity type, then choose **Agent Runtime** (when provisioning via API or Terraform, set the trusted service principal to `ags.cloud.tencent.com`).
3. Attach the managed policy **`QcloudTCRReadOnlyAccess`**. This is required even for CCR Personal—attaching only `QcloudCCRReadOnlyAccess` fails sandbox tool creation with `AuthFailure.Registry`.
4. Name the role (for example `grasp-ags-pull`) and record its ARN: `qcs::cam::uin/<owner-UIN>:roleName/grasp-ags-pull`.

For least-privilege scoping to specific repositories, follow the minimal policy example in the [Tencent Cloud documentation](https://cloud.tencent.com/document/product/1814/129691).

### 2. Permissions for the publishing account {#permissions}

The sub-account running the preparation script needs the permissions below (which can be scoped to your release tool-name prefix):

| Service | Actions |
| --- | --- |
| AGS | `CreatePreCacheImageTask`, `DescribePreCacheImageTask`, `CreateSandboxTool`, `DescribeSandboxToolList`; add `DeleteSandboxTool` and `DeletePreCacheImage` to retire old releases |
| CAM | `cam:PassRole` on the pull role created above |
| Registry | Image push access (a CI account is sufficient) |

Example custom policy for `cam:PassRole`:

```json
{
  "version": "2.0",
  "statement": [
    {"effect": "allow", "action": ["cam:PassRole"],
     "resource": ["qcs::cam::uin/<owner-UIN>:roleName/grasp-ags-pull"]}
  ]
}
```

### 3. Credentials {#credentials}

Two separate credentials are required. Supply both strictly through environment variables—never via command-line arguments, config files, or Git:

| Credential | Source | Used by |
| --- | --- | --- |
| Tencent Cloud API key (`TENCENTCLOUD_SECRET_ID` / `TENCENTCLOUD_SECRET_KEY`, plus `TENCENTCLOUD_SESSION_TOKEN` for STS temporary credentials) | Publishing sub-account API key or temporary STS token | Preparation tool: image precache and sandbox tool creation |
| AGS API key | AGS console API Key management or `CreateAPIKey` API | Preparation tool probe (`E2B_API_KEY`) and the running sandbox gateway |

## Step 1: Build and push the image {#image}

Because AGS executes the image directly, `envd` must be baked in. The repository's `ags.Dockerfile` layers [Tencent's modified envd](https://cloud.tencent.com/document/product/1814/137275) `v0.5.14` and standard E2B login environment files onto a digest-pinned Grasp environment image without altering anything else.

From the repository root:

```bash
export SANDBOX_OCI_IMAGE=ghcr.io/cocofhu/universal-sandbox@sha256:<environment-image-digest>
export AGS_IMAGE_TAG=<registry>/<namespace>/grasp-ags:<version>

docker build --platform=linux/amd64 \
  -f sandbox-gateway/deploy/e2b/ags.Dockerfile \
  --build-arg BASE_IMAGE="$SANDBOX_OCI_IMAGE" \
  -t "$AGS_IMAGE_TAG" sandbox-gateway/deploy/e2b
docker push "$AGS_IMAGE_TAG"
```

Record the `digest: sha256:…` printed on the final line of `docker push`. Always pin the base environment image by `@sha256:`; for desktop templates, supply the digest of `universal-sandbox:<version>-desktop`.

## Step 2: Publish the sandbox tool {#publish}

```bash
python3 -m venv /tmp/grasp-ags-builder
/tmp/grasp-ags-builder/bin/python -m pip install -r sandbox-gateway/deploy/e2b/requirements-ags.txt

# Export TENCENTCLOUD_SECRET_ID, TENCENTCLOUD_SECRET_KEY, and E2B_API_KEY (the AGS API key) first.
/tmp/grasp-ags-builder/bin/python sandbox-gateway/deploy/e2b/prepare-ags-template.py \
  --image "$AGS_IMAGE_TAG@sha256:<digest-from-push>" \
  --registry-type enterprise \
  --role-arn "qcs::cam::uin/<owner-UIN>:roleName/grasp-ags-pull" \
  --region ap-guangzhou \
  --tool-name grasp-standard-v1 \
  --name standard \
  --cpu-count 4 --memory-mb 8192 \
  --output /tmp/grasp-ags-template.json
```

| Flag | Meaning |
| --- | --- |
| `--image` | `repository:tag@sha256:digest`; passed verbatim to AGS so precache and tool creation fail if the tag was repointed |
| `--registry-type` | `enterprise` (TCR Enterprise) or `personal` (CCR Personal) |
| `--role-arn` | Pull role ARN created in the previous step |
| `--tool-name` | New sandbox tool name; increment the version per release (such as `grasp-standard-v2`) |
| `--name` | Template key in the gateway YAML, matching `profile` in `sandbox.pools[]` |
| `--cpu-count` / `--memory-mb` | Sandbox compute size; memory must be a multiple of `1024` |
| `--storage-gib` | Disk tier: `1`, `5`, `10`, or `20` (default `20`) |
| `--minimum-workspace-gib` | Minimum free space required in `/root/workspace` at startup; defaults to disk tier minus `1` and must remain below the tier |
| `--desktop` | Marks the image as desktop variant, checks desktop dependencies, and requires at least `4` CPU, `8192` MiB RAM, and `10` GiB workspace (requires the `20` GiB tier) |
| `--dry-run` | Validates arguments locally without calling Tencent Cloud |

The script executes three stages sequentially:

1. **Precache the image** using the full `tag@digest` reference; AGS rejects the call if the tag moved, and the script cross-checks the resulting digest.
2. **Create the sandbox tool** with the same `tag@digest`, start command `/usr/bin/envd`, `/health` probe, port `49983` (`envd`), and public networking; waits for `ACTIVE` and re-verifies the digest.
3. **Probe**: launches an isolated temporary sandbox (no public ingress/egress, 5-minute TTL) to validate the bootstrap script, `IMAGE_LEVEL`, every agent CLI, the real `envd` version (`>= 0.3.0`), and usable free space before deleting it.

Typical timings: ~4 minutes to precache the standard image (~6 minutes for desktop), plus seconds each for tool creation and probing. Re-running against the same tag reuses the existing precache.

A successful run writes two ready-to-use configuration blocks into the output JSON:

```json
{
  "status": "passed",
  "envdVersion": "0.5.14",
  "workspaceAvailableBytes": 21052461056,
  "gatewayE2B": {"dialect": "tencent-ags", "apiURL": "https://api.ap-guangzhou.tencentags.com"},
  "gatewayTemplates": {"standard": {"templateID": "sdt-xxxxxxxx", "cpuCores": 4, "memoryMB": 8192, "diskGi": 19}}
}
```

On failure, `stage` indicates where execution stopped (`precache`, `tool`, `probe`, or `cleanup`), `message` describes the error, and `toolStatusReason` includes Tencent Cloud's error code when tool creation fails. If `tool` or `probe` fails, the created tool is preserved and its `toolID` is printed for inspection; delete it in the AGS console once diagnosed.

AGS locks the image digest at sandbox tool creation time—overwriting the tag later does not alter new sandboxes launched from that tool. Even so, always publish under a fresh tag and enable tag immutability in TCR Enterprise for clear auditability.

Publish the desktop template separately:

```bash
/tmp/grasp-ags-builder/bin/python sandbox-gateway/deploy/e2b/prepare-ags-template.py \
  --image "$AGS_DESKTOP_IMAGE_TAG@sha256:<digest>" \
  --registry-type enterprise --role-arn "qcs::cam::uin/<owner-UIN>:roleName/grasp-ags-pull" \
  --tool-name grasp-desktop-v1 --name desktop --desktop \
  --cpu-count 4 --memory-mb 8192 --minimum-workspace-gib 10 \
  --output /tmp/grasp-ags-desktop.json
```

## Step 3: Configure the gateway and Grasp {#configure}

Copy `gatewayE2B` and `gatewayTemplates` into your gateway YAML outside the repository (starting from `sandbox-gateway/deploy/e2b/gateway.example.yaml`):

```yaml
driver: e2b
e2b:
  dialect: tencent-ags
  apiURL: https://api.ap-guangzhou.tencentags.com
  defaultTemplate: standard
  templates:
    standard: {templateID: sdt-xxxxxxxx, cpuCores: 4, memoryMB: 8192, diskGi: 19}
    desktop:  {templateID: sdt-yyyyyyyy, cpuCores: 4, memoryMB: 8192, diskGi: 10}
```

Leave `sandboxURL` unset so the gateway uses the per-sandbox hostname returned by AGS. `defaultTemplate` may be omitted when only one template is defined.

Create a permission-restricted env file outside the repository (for example `/absolute/private/grasp-ags.env`):

```dotenv
GRASP_CONFIG=/absolute/private/grasp.yaml
E2B_GATEWAY_CONFIG=/absolute/private/gateway.ags.yaml
E2B_API_KEY=<AGS-API-key>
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
GRASP_SECRETS_KEY=<stable-encryption-key>
GRASP_PUBLIC_ADVERTISE=https://grasp.example.com
GRASP_MCP_LISTEN=127.0.0.1:8094
GRASP_MCP_ADVERTISE=https://grasp-callback.example.com
```

Use a Redis instance reachable from the gateway. Generate a dedicated state key once per pool with `openssl rand -base64 32` and keep a separate backup. For multiple replicas, configure [private peer origins](gateway.md#replicas). Preserve the key, Redis URL and PostgreSQL database across replacements. Compose sets `SBGW_DB_DSN` for the gateway. Set it explicitly for a standalone deployment.

Create the S3 bucket first. Mount the SSH private keys named `sandbox` and `gateway` from `GRASP_SSH_SECRETS_DIR`. Every controller must use the same keys.

- Forward WebSocket upgrades for `/runner` to the pool Gateway on port 8093. Preserve authorization and identity headers. Runners keep one outbound connection.
- `E2B_API_KEY` holds the AGS API key used by the gateway.
- Use `SBGW_BOOTSTRAP_URL` for the pool HTTPS origin. Forward only `/bootstrap/` to the Gateway download listener on port 8091. Restrict Server port 8092 and Gateway control port 8090 to private traffic.
- Set `GRASP_MCP_ADVERTISE` to one HTTPS origin reachable by the Runner. Proxy that hostname only to `GRASP_MCP_LISTEN` on 127.0.0.1:8094. Keep the browser, embed routes and bundle delivery on their own listeners.
- You can alternatively supply `E2B_DIALECT=tencent-ags` and `E2B_API_URL=https://api.ap-guangzhou.tencentags.com` via environment variables, which take precedence over YAML.

Start the stack and issue an installation code:

```bash
bash deploy/postgres/credentials.sh /absolute/private/postgres.env
docker compose --env-file /absolute/private/grasp-ags.env --env-file /absolute/private/postgres.env -f compose.e2b.yaml config --quiet
docker compose --env-file /absolute/private/grasp-ags.env --env-file /absolute/private/postgres.env -f compose.e2b.yaml up -d --build
docker compose --env-file /absolute/private/grasp-ags.env --env-file /absolute/private/postgres.env -f compose.e2b.yaml exec -T server /app/grasp-server setup-code
```

Create the initial admin using the installation code in the web UI. To route sessions to the desktop template, configure `profile: desktop` on `sandbox.pools[]`.

## Step 4: Verify and known limitations {#verify}

The template probe does not replace end-to-end verification. Launch a Conversation in Grasp and confirm:

- the session starts cleanly and the agent reads/writes `/root/workspace` and finishes a turn;
- the terminal, browser IDE (code-server), and app preview work, and MCP calls reach Grasp;
- after **Stop environment**, reopening resumes the same sandbox with files and background processes intact;
- with the SSH gateway enabled, a local IDE connects cleanly; see [Local IDE](/en/help/local-ide/);
- on the desktop template, the desktop streams cleanly, desktop MCP captures screenshots and launches apps, and Blender MCP manipulates scenes;
- deleting the session removes the corresponding sandbox instance from the AGS console.

**Verified status and current limitations**: In `ap-guangzhou` benchmarks, sandboxes reach ready in roughly 10–13 seconds, pause in ~10 seconds, and resume in 1–4 seconds, with SSH, IDE, previews, CDP, noVNC, desktop MCP, and Blender MCP verified across resume. Capabilities not yet verified on AGS include Docker-in-Docker inside sandboxes, multiple snapshots (`sandbox_backup.keep > 1`), and VPC private networking.

## Releases and rollback {#release}

- To upgrade the environment image, push a new tag (never overwrite an existing tag), publish with a new `--tool-name`, update `templateID` in the gateway YAML, and restart the gateway.
- Retain the previous sandbox tool so rolling back requires only restoring the previous `templateID`; existing sandboxes continue unaffected.
- For a gradual rollout, deploy a separate Gateway and select it for new allocations with `sandbox.default_pool`.
- For multi-region deployments, precache and create tools per region and run one gateway per region with a separate `apiURL`, gateway database and state key.
- Delete retired tools and precaches in the AGS console; precaches still referenced by active sandboxes are protected against deletion.

Billing covers AGS CPU/memory runtime and storage, with paused sandboxes, precache, and registry billed separately; see [Tencent Cloud billing](https://cloud.tencent.com/document/product/1814/133249).

## Troubleshooting {#troubleshooting}

| Symptom | Cause and fix |
| --- | --- |
| `toolStatusReason` is `AuthFailure.Registry` | Pull role lacks `QcloudTCRReadOnlyAccess` or its trusted entity type is not set to Agent Runtime |
| `CreateSandboxTool was rejected` with `UnauthorizedOperation` | Publishing sub-account lacks required AGS actions or `cam:PassRole` |
| `does not resolve to the supplied digest` or `the precached image digest differs from the pinned --image digest` | Tag was overwritten with another image; re-verify the digest or push under a fresh tag |
| Sandbox tool `FAILED` with `DependencyUnavailable` | Platform could not pull the image (typically cross-region or transient registry failure); verify same-region registry and retry |
| `private dependency/capacity probe failed` | Image is not a matching Grasp environment image, or `envd`, CLIs, or bootstrap are out of sync; rebuild from the matching release image |
| Insufficient free space | `--minimum-workspace-gib` exceeds usable space for the disk tier (`20 GiB` tier allows at most `19`) |
| Bootstrap fails or times out after session creation | Under `tencent-ags` the gateway relies on the preparation probe for real `envd` version checks; ensure the tool was published via `prepare-ags-template.py` rather than created manually or built with an outdated `envd` |
| Gateway log reports `unsupported envd version` | Gateway YAML is missing `dialect: tencent-ags`, or the gateway binary is outdated |
| Gateway log reports `cwd '/workspace' does not exist` | Gateway binary is outdated; upgrade to a release supporting `tencent-ags` |
| New session stalls while downloading the runtime bundle | Check the pool download URL `SBGW_BOOTSTRAP_URL` and private upstream `SBGW_BOOTSTRAP_SOURCE` |

See [Gateway options](/en/help/gateway-reference/#e2b) for all settings and the full [E2B deployment guide](https://github.com/cocofhu/grasp/blob/main/sandbox-gateway/deploy/e2b/README.md).
