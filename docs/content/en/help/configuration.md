---
title: Deploy and configure Grasp
navTitle: Deployment configuration
description: Choose Docker, Kubernetes, or E2B, and understand where settings live, which value takes precedence, and when changes take effect.
section: deploy
order: 10
keywords: [configuration, YAML, env, .env, CONFIG_PATH, Compose, SBGW_CONFIG, production, Docker, Kubernetes, E2B]
---

## Choose where to configure {#where-to-configure}

| What you want to change | Where | When it takes effect |
| --- | --- | --- |
| API accounts and tool authorizations | Settings → Credentials | Agents resolve bound credentials at runtime; follow UI prompts to reopen affected sessions after updates. |
| Models, coding tools and reasoning options | Settings → Credentials → Model groups, then bind on the agent | Mid-chat switches apply on the next turn. |
| Git repositories, clone credentials, and commit identity | Settings → Repositories | Resolved whenever a sandbox starts or restores. |
| Capacity, idle reclaim, memory override, and agent inactivity | Settings → General | Applied after saving; see [General settings](/en/help/settings/) for per-field timing. |
| Ports, database, auth, and Gateway pools | Grasp YAML or server environment variables | Restart the affected service after changes. |
| Images, templates, CPU, memory, disk, and networking | Backend-specific Gateway YAML | Restart the Gateway and verify with a new sandbox. |

Grasp reads its YAML file from `CONFIG_PATH` (default `config.yaml`), while the Gateway reads `-config` or `SBGW_CONFIG`. Configure each pool on Server and provide each Gateway with its own backend configuration.

Set `sandbox.pools[].control_url` on Server. On the Gateway, set the matching `SBGW_POOL_ID`, the private `SBGW_CONTROL_ADDR` and a dedicated `SBGW_RUNNER_ADDR`. Publish one stable `SBGW_RUNNER_URL` per pool. The release Compose file maps `SBGW_RUNNER_PORT` to the Gateway listener and WSS URL. Sandbox startup uses a short-lived grant on Gateway port 8091. Gateway reads the published batch from Server on private port 8092. MCP, artifacts and authorized references use separately authenticated platform routes.

## Choose a sandbox backend {#backends}

| Backend | Best suited for | Gateway configuration focus |
| --- | --- | --- |
| Docker | Local evaluation or single-host self-hosting | Container image, resource caps, and networking; sandboxes share host CPU and memory unless capped. |
| Kubernetes | Running sandboxes on an existing cluster | Cluster credentials, namespace, scheduling, storage class, and quotas; defaults to `2` CPU, `4096` MiB RAM, and `25` GiB disk per sandbox. |
| E2B | MicroVM templates and instant snapshots | API endpoint and built template IDs; actual compute resources come from the template. |

Follow the deployment guide for your chosen backend: [Docker](/en/help/deploy-docker/) · [Kubernetes](/en/help/deploy-kubernetes/) · [E2B](/en/help/deploy-e2b/) · [Public cloud sandboxes](/en/help/deploy-cloud/).

Gateway selects the sandbox image or template. Release Compose maps `SANDBOX_IMAGE` to the Docker Gateway's image setting. Closing one conversation keeps the project running. E2B reclaims idle sandboxes after `360` minutes by default. See [Sandbox lifecycle](/en/help/sandbox-lifecycle/).

## Determine the effective value {#precedence}

- Standard server options resolve in order: **process environment → YAML → built-in default**.
- Fields editable in General settings resolve in order: **process environment → saved UI value → YAML → built-in default**. Setting the matching environment variable locks the UI field.
- Compose reads `.env` for variable substitution; verify that new keys are actually passed through container `environment` entries or mounted config files.
- Grasp's memory override defaults to `0` (defer to the Gateway or template). If an older installation saved a nonzero value in the UI, reset it to `0` so new sandboxes follow the Gateway configuration again.

## Tell the time limits apart {#time-limits}

| Setting | Start condition and scope |
| --- | --- |
| `sandbox.idle_ttl_minutes` (default `360` minutes) | Starts after an E2B model turn completes with an empty queue; triggers snapshot save and reclaim when elapsed. |
| `sandbox.chat_idle_timeout_seconds` (default `1200` seconds) | Detects a stalled turn when neither output nor sandbox activity occurs during execution. |
| `sandbox.sandbox_create_timeout_seconds` (default `1200` seconds) | Waits for the Gateway to report sandbox readiness, including cold start; align with the Gateway's `server.finalizeTimeoutSeconds`. |

## Credentials, access, and backups {#secrets}

Production deployments require explicit admin accounts, a persisted `GRASP_SECRETS_KEY`, and verified reachability for both `public_advertise` (from browsers) and `mcp_advertise` (from inside sandboxes). See the dedicated guides:

- [Storage and backups](/en/help/storage/): PostgreSQL and MySQL setup, credential encryption key, attachment storage, workspace archives and S3, and backup/restore procedures.
- [Accounts and security](/en/help/security/): deployment modes, login accounts and admin roles, advertised URLs, iframe embedding, and preview/share link boundaries.
- [Local IDE](/en/help/local-ide/): built-in SSH gateway setup and client access.

## Other platform options {#other-options}

| Setting | Default | Effect |
| --- | --- | --- |
| `sandbox.env` / `GRASP_SANDBOX_ENV` | empty | Shared environment variables injected into every sandbox (`K=V,K2=V2` in env form); keep secrets in Credentials instead |
| `sandbox.opencode_catalog_url` / `GRASP_OPENCODE_CATALOG_URL` | `https://models.dev/api.json` | OpenCode model catalog URL; point to an internal mirror when egress is restricted |
| `github.oauth_client_id` / `GRASP_GITHUB_OAUTH_CLIENT_ID` | empty | Client ID of a GitHub OAuth App with Device Flow enabled; unlocks Sign in with GitHub, see [Repositories and Git access](/en/help/repositories/#github-login) |
| `codex_login.refresh_lead` / `codex_login.check_interval` | `96h` / `10m` | Renewal lead time and poll interval for Codex ChatGPT logins; only the platform holds refresh tokens while sandboxes receive stripped copies |
| `codex_login.auth_base_url` | `https://auth.openai.com` | Authentication endpoint for Codex token renewal and device-code sign-in; honors `HTTPS_PROXY` |
| `plugins.desktop-browser.max_tabs` and related | `16` | Concurrency cap and idle cleanup for sandbox desktop preview tabs; see the [full Grasp example config](https://github.com/cocofhu/grasp/blob/main/deploy/grasp/config.example.yaml) |

See the [Configuration index](/en/help/configuration-reference/) for the complete list of server options.

## Verify the deployment {#verify}

1. Check Grasp at `/api/health`. In each Compose Gateway container run `curl -q -fsS --noproxy '*' http://127.0.0.1:8090/readyz`. Success confirms that the local Gateway control listener returned HTTP 200 at `/readyz`. Check the configured pool and driver in the startup logs.
2. Open Settings → General to confirm effective values, value sources, and environment lock states.
3. Start a Conversation with your target agent and confirm its Gateway pool, template, resources, and preview URL; follow [First run](/en/guide/first-run/) to validate models and repository cloning.
4. For Gateway and sandbox runtime keys, see [Gateway options](/en/help/gateway-reference/) and the full [deployment reference](https://github.com/cocofhu/grasp/blob/main/CONFIGURATION.md).
