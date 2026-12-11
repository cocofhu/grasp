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
| Models, coding tools, and reasoning options | Settings → Credentials → Model groups, then bind on the agent | Mid-session switches apply on the next turn; automated runs use the default group. |
| Git repositories, clone credentials, and commit identity | Settings → Repositories | Resolved whenever a sandbox starts or restores. |
| Capacity, idle reclaim, memory override, and agent inactivity | Settings → General | Applied after saving; see [General settings](/en/help/settings/) for per-field timing. |
| Ports, database, auth, and gateway connections | Grasp YAML or server environment variables | Restart the affected service after changes. |
| Images, templates, CPU, memory, disk, and networking | Backend-specific gateway YAML | Restart the gateway and verify with a new sandbox. |
| Node instructions, hard duration caps, and human gates | Workflow canvas | Save and publish for subsequent runs. |

Grasp reads its YAML file from `CONFIG_PATH` (default `config.yaml`), while the sandbox gateway reads `-config` or `SBGW_CONFIG`. Every deployment pairs one Grasp server configuration with one backend-specific gateway configuration.

## Choose a sandbox backend {#backends}

| Backend | Best suited for | Gateway configuration focus |
| --- | --- | --- |
| Docker | Local evaluation or single-host self-hosting | Container image, resource caps, and networking; sandboxes share host CPU and memory unless capped. |
| Kubernetes | Running sandboxes on an existing cluster | Cluster credentials, namespace, scheduling, storage class, and quotas; defaults to `2` CPU, `4096` MiB RAM, and `25` GiB disk per sandbox. |
| E2B | MicroVM templates and instant snapshots | API endpoint and built template IDs; actual compute resources come from the template. |

Follow the deployment guide for your chosen backend: [Docker](/en/help/deploy-docker/) · [Kubernetes](/en/help/deploy-kubernetes/) · [E2B](/en/help/deploy-e2b/) · [Public cloud sandboxes](/en/help/deploy-cloud/).

The sandbox gateway owns image and template selection. Release Compose maps `SANDBOX_IMAGE` into the Docker gateway image setting, while legacy server-side `sandbox.image` and `GRASP_SANDBOX_IMAGE` keys are retired. Docker and Kubernetes sandboxes keep running until stopped, closed, or cancelled; E2B sandboxes reclaim after `360` minutes of inactivity by default. See [Sandbox lifecycle](/en/help/sandbox-lifecycle/).

## Determine the effective value {#precedence}

- Standard server options resolve in order: **process environment → YAML → built-in default**.
- Fields editable in General settings resolve in order: **process environment → saved UI value → YAML → built-in default**. Setting the matching environment variable locks the UI field.
- Compose reads `.env` for variable substitution; verify that new keys are actually passed through container `environment` entries or mounted config files.
- Grasp's memory override defaults to `0` (defer to the gateway or template). If an older installation saved a nonzero value in the UI, reset it to `0` so new sandboxes follow the gateway configuration again.

## Tell the time limits apart {#time-limits}

| Setting | Start condition and scope |
| --- | --- |
| `sandbox.idle_ttl_minutes` (default `360` minutes) | Starts after an E2B model turn completes with an empty queue; triggers snapshot save and reclaim when elapsed. |
| `sandbox.chat_idle_timeout_seconds` (default `1200` seconds) | Detects a stalled turn when neither output nor sandbox activity occurs during execution. |
| Canvas node duration (falls back to `sandbox.agent_node_hard_cap_hours`, default `24` hours) | Caps cumulative execution time for a single agent node. |
| `sandbox.sandbox_create_timeout_seconds` (default `1200` seconds) | Waits for the gateway to report sandbox readiness, including cold start; align with the gateway's `server.finalizeTimeoutSeconds`. |

## Credentials, access, and backups {#secrets}

Production deployments require explicit admin accounts, a persisted `GRASP_SECRETS_KEY`, and verified reachability for both `public_advertise` (from browsers) and `mcp_advertise` (from inside sandboxes). See the dedicated guides:

- [Storage and backups](/en/help/storage/): SQLite, MySQL, and PostgreSQL setup, credential encryption key, attachment storage, workspace archives and S3, and backup/restore procedures.
- [Accounts and security](/en/help/security/): deployment modes, login accounts and admin roles, advertised URLs, iframe embedding, and preview/share link boundaries.
- [Local IDE](/en/help/local-ide/): built-in SSH gateway setup and client access.

## Other platform options {#other-options}

| Setting | Default | Effect |
| --- | --- | --- |
| `engine.node_auto_retry_max` / `GRASP_NODE_AUTO_RETRY` | `3` | Automatic retries when a workflow node encounters a retryable failure |
| `engine.session_runs` / `GRASP_SESSION_RUNS` | `false` | Enable session execution for new runs of workflows with only input, agent and output nodes and success and rollback edges |
| `sandbox.sandbox_max_attempts` / `sandbox.sandbox_retry_backoff_seconds` (`GRASP_SANDBOX_MAX_ATTEMPTS` / `GRASP_SANDBOX_RETRY_BACKOFF_SEC`) | `3` / `2` s | Attempt count and base backoff for retryable sandbox faults |
| `sandbox.env` / `GRASP_SANDBOX_ENV` | empty | Shared environment variables injected into every sandbox (`K=V,K2=V2` in env form); keep secrets in Credentials instead |
| `sandbox.opencode_catalog_url` / `GRASP_OPENCODE_CATALOG_URL` | `https://models.dev/api.json` | OpenCode model catalog URL; point to an internal mirror when egress is restricted |
| `github.oauth_client_id` / `GRASP_GITHUB_OAUTH_CLIENT_ID` | empty | Client ID of a GitHub OAuth App with Device Flow enabled; unlocks Sign in with GitHub, see [Repositories and Git access](/en/help/repositories/#github-login) |
| `codex_login.refresh_lead` / `codex_login.check_interval` | `96h` / `10m` | Renewal lead time and poll interval for Codex ChatGPT logins; only the platform holds refresh tokens while sandboxes receive stripped copies |
| `codex_login.auth_base_url` | `https://auth.openai.com` | Authentication endpoint for Codex token renewal and device-code sign-in; honors `HTTPS_PROXY` |
| `browser.max_tabs` and related | `16` | Concurrency cap and idle cleanup for sandbox desktop preview tabs; see the [full Grasp example config](https://github.com/cocofhu/grasp/blob/main/server/config.example.yaml) |

See the [Configuration index](/en/help/configuration-reference/) for the complete list of server options.

## Verify the deployment {#verify}

1. Check Grasp `/api/health` and gateway `/healthz`, then inspect startup logs to confirm the active backend and configuration sources.
2. Open Settings → General to confirm effective values, value sources, and environment lock states.
3. Start a Solo session with your target agent and confirm its gateway, template, resources, and preview URL; follow [First run](/en/guide/first-run/) to validate models and repository cloning.
4. For gateway and sandbox runtime keys, see [Gateway options](/en/help/gateway-reference/) and the full [deployment reference](https://github.com/cocofhu/grasp/blob/main/CONFIGURATION.md).
