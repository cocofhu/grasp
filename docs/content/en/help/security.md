---
title: Accounts, addresses, and deployment security
navTitle: Accounts and security
description: Configure login accounts and admins, deployment mode, browser and sandbox addresses, page embedding, and the security boundary of preview and share links.
section: deploy
order: 14
keywords: [accounts, login, setup code, setup-code, admin, trusted_proxies, rate limit, deployment_mode, production, local-demo, public_advertise, mcp_advertise, frame_ancestors, embedding, security]
---

## Deployment mode {#deployment-mode}

`server.deployment_mode` / `GRASP_DEPLOYMENT_MODE` defines the deployment's trust boundary:

| Value | Intended for | Behavior |
| --- | --- | --- |
| `development` (default) | Local source development | Relaxes production-only checks for local development and debugging |
| `local-demo` | The `./start.sh` release stack | Local evaluation only, restricted to loopback |
| `production` | Shared or public deployments | Requires an explicit credential encryption key; subdomain previews require HTTPS on a separate registrable domain |

Always use `production` for shared, remote, or production deployments.

## Login accounts {#accounts}

Accounts are stored in the Grasp database. Web sessions (`/api`) and the SSH gateway share these accounts, while external `/v1` workflow triggers authenticate with per-workflow API keys.

1. Start a fresh deployment with an empty database, then issue a one-time installation code from the deployment terminal:

   | Deployment | Command |
   | --- | --- |
   | `./start.sh` release stack | `./start.sh setup-code` |
   | Source stack | `./start.sh dev setup-code` |
   | [Docker](/en/help/deploy-docker/) | `docker compose … exec -T grasp /app/grasp-server setup-code` |
   | [Kubernetes](/en/help/deploy-kubernetes/) | `kubectl -n grasp-system exec deployment/grasp -- /app/grasp-server setup-code` |
   | [E2B](/en/help/deploy-e2b/) | `docker compose … exec -T server /app/grasp-server setup-code` |

2. On the login page, enter the installation code, a username, and a password to create the initial administrator. The code remains valid for 30 minutes and expires immediately upon use.
3. After signing in, change your password under **Account**. Admins use **Manage accounts** to create users, assign admin or member roles, disable accounts, and reset passwords; at least one enabled admin must remain.

- Usernames must be 3–32 characters using letters, digits, dots, underscores, or hyphens; passwords must be at least 12 characters and at most 72 bytes.
- `auth.session_ttl` / `GRASP_AUTH_SESSION_TTL` sets login session duration (`168h` by default; forms such as `7d` are also accepted).

### Login rate limits {#rate-limit}

Rate limiting uses a one-minute window: initial setup, login, and password changes share a cap of 10 attempts per source IP, with at most 5 attempts per account from the same source.

Behind a reverse proxy, set `server.trusted_proxies` / `GRASP_TRUSTED_PROXIES` to the proxy IP addresses or private CIDR ranges Grasp actually observes, and configure the proxy to set a trusted client IP header. Otherwise all users behind the proxy share one rate-limit bucket and concurrent logins hit `429`. Because Kubernetes Ingress Pod IPs change across restarts, specify a CIDR range rather than a single `/32`. Direct deployments should use `[]`. Restart Grasp after changing this setting.

### Administrator permissions {#admins}

Admin accounts can additionally:

- save changes under Settings → General; see [General settings](/en/help/settings/);
- edit model pricing in usage analytics;
- run workspace maintenance operations;
- connect to any sandbox through the SSH gateway. Regular members may connect only to their own Solo sandboxes, and `ssh_gateway.admins_only` restricts access solely to admins; see [Local IDE](/en/help/local-ide/).

## Addresses {#addresses}

| Setting | Default | Purpose |
| --- | --- | --- |
| `server.public_advertise` / `GRASP_PUBLIC_ADVERTISE` | `http://localhost:<port>` | External address browsers use to reach Grasp, used when building preview proxy links |
| `server.mcp_advertise` / `GRASP_MCP_ADVERTISE` | `http://host.docker.internal:<port>` | Address sandboxes use to reach Grasp for runtime and configuration bundles and MCP calls |

`mcp_advertise` must be reachable **from inside each sandbox** and point to the API endpoint serving `/mcp/runs/:runId` rather than a static-frontend-only host. The gateway data channel does not replace this path. If sandboxes stall during startup or agents cannot call grasp-tool, verify this setting first. See [Architecture](/en/guide/architecture/#network) for the full connection map.

## Embedding in another portal {#embedding}

Embedding Grasp inside an iframe is blocked by default. To permit it, list allowed origins in `server.frame_ancestors` / `GRASP_FRAME_ANCESTORS` separated by spaces or commas (for example `https://portal.example.com`).

## Preview and share links {#preview-links}

- App previews are served through Grasp's path proxy, where the URL itself acts as a bearer capability; verify who should see the preview before sharing it.
- For wildcard-subdomain previews, `preview.expose.subdomain.base_url` accepts domain names only (not IP addresses); `production` mode requires HTTPS on a separate registrable domain from the platform so preview pages cannot access platform cookies. See [Gateway and previews](/en/help/gateway/#preview).
- Temporary gate approval links expose only the permissions selected at creation (reply, cancel, decide, or live preview). They can be regenerated or revoked at any time, and creation, access, and revocation are audited; see [Tracking and audit](/en/help/tracking/#audit).
- Sandbox CDP and noVNC endpoints carry no application-level authentication and remain private to the container or cluster network; users always reach the desktop through Grasp's proxy.

## Agent credentials {#agent-credentials}

Logins, API keys, config files and SSH keys for Agents are stored encrypted and written into a sandbox only when an Agent calls `use_credential`; every use is recorded as the audit event `credential.use`. Once written, the plaintext is readable by code the Agent runs. The platform masks registered values in Agent output, tool records and audit logs, and takes them back from sandboxes when a credential is changed, disabled or deleted. Personal credentials are visible only to their owner and that owner's Solo sessions; workflows can only use shared ones. See [Agent credentials](/en/help/agent-credentials/#security).

## Before going live {#checklist}

1. `GRASP_DEPLOYMENT_MODE=production`, the initial admin has been created via installation code, and `trusted_proxies` matches the active proxy CIDR.
2. `GRASP_SECRETS_KEY` is configured and backed up; see [Storage and backups](/en/help/storage/#secrets-key).
3. Grasp and the sandbox gateway share a strong random API key, and the gateway is not exposed to the public internet.
4. `public_advertise` serves over HTTPS and `mcp_advertise` is reachable from inside sandboxes.
5. Ports such as `8080` and `8899` are restricted to required networks; open the SSH gateway port separately if enabled.
