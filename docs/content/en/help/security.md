---
title: Accounts, addresses, and deployment security
navTitle: Accounts and security
description: Configure login accounts and admins, deployment mode, browser and sandbox addresses, page embedding, and the security boundary of preview and share links.
section: deploy
order: 14
keywords: [accounts, login, setup code, setup-code, admin, trusted_proxies, rate limit, deployment_mode, production, local-demo, public_advertise, mcp_advertise, frame_ancestors, embedding, security]
---

## Deployment mode {#deployment-mode}

`server.deployment_mode` / `GRASP_DEPLOYMENT_MODE` describes the trust boundary of a deployment.

| Value | For | Behavior |
| --- | --- | --- |
| `development` (default) | Source development | The default |
| `local-demo` | The `./start.sh` release stack | Local trials only, loopback only |
| `production` | Shared or public deployments | Requires an explicit credential encryption key; subdomain previews require HTTPS on a different registrable domain |

Use `production` for any shared, remote, or production deployment.

## Login accounts {#accounts}

Accounts live in the Grasp database, and web login, the API and the SSH gateway share them.

1. Start a fresh deployment with an empty database, then issue a one-time installation code from the deploy terminal:

   | Deployment | Command |
   | --- | --- |
   | `./start.sh` release stack | `./start.sh setup-code` |
   | Source stack | `./start.sh dev setup-code` |
   | [Docker](/en/help/deploy-docker/) | `docker compose … exec -T grasp /app/grasp-server setup-code` |
   | [Kubernetes](/en/help/deploy-kubernetes/) | `kubectl -n grasp-system exec deployment/grasp -- /app/grasp-server setup-code` |
   | [E2B](/en/help/deploy-e2b/) | `docker compose … exec -T server /app/grasp-server setup-code` |

2. On the login page, enter the installation code, a username and a password to create the first admin. The code is valid for 30 minutes and expires once used.
3. After signing in, change your password under "Account". Admins use "Manage accounts" to create accounts, make them admins or members, disable them and reset passwords; at least one enabled admin must remain.

- Usernames are 3–32 letters, digits, dots, underscores or hyphens; passwords are at least 12 characters and at most 72 bytes.
- `auth.session_ttl` / `GRASP_AUTH_SESSION_TTL` sets how long a login lasts, `168h` by default; forms like `7d` work too.

### Login rate limits {#rate-limit}

The window is one minute: first-time setup, login and password changes share 10 attempts per source IP, and at most 5 per account from the same source.

Behind a reverse proxy, set `server.trusted_proxies` / `GRASP_TRUSTED_PROXIES` to the proxy IPs or private ranges Grasp actually sees, and have the proxy set a trusted client IP header. Otherwise everyone behind the proxy shares one allowance and concurrent logins get 429. Kubernetes Ingress Pod IPs change, so use a range rather than a single `/32`. Direct deployments use `[]`. Restart Grasp after changing it.

### What admins can do {#admins}

Admin accounts can also:

- save Settings → General, see [General settings](/en/help/settings/);
- edit model prices in usage analytics;
- run workspace maintenance;
- enter any sandbox through the SSH gateway. Other accounts can only enter their own Solo sandboxes, and `ssh_gateway.admins_only` restricts it to admins; see [Local IDE](/en/help/local-ide/).

## Addresses {#addresses}

| Setting | Default | Purpose |
| --- | --- | --- |
| `server.public_advertise` / `GRASP_PUBLIC_ADVERTISE` | `http://localhost:<port>` | The address browsers use for Grasp, used for preview proxy links |
| `server.mcp_advertise` / `GRASP_MCP_ADVERTISE` | `http://host.docker.internal:<port>` | The address sandboxes use to reach Grasp for runtime and configuration bundles and MCP |

`mcp_advertise` must be reachable **from inside the sandbox** and point at the API entry that serves `/mcp/runs/:runId`, not a front-end-only host. The gateway data channel does not replace it. When sandboxes never become ready or agents cannot reach grasp-tool, check this first. For all connection directions, see [Architecture](/en/guide/architecture/#network).

## Embedding in another portal {#embedding}

Other sites cannot embed Grasp in an iframe by default. To allow it, list origins in `server.frame_ancestors` / `GRASP_FRAME_ANCESTORS`, separated by spaces or commas, for example `https://portal.example.com`.

## Preview and share links {#preview-links}

- App previews open through Grasp's path proxy, and the link itself is the credential. Check who can see the content before sharing it.
- For wildcard-subdomain previews, `preview.expose.subdomain.base_url` accepts host names only, not IPs; production requires HTTPS on a different registrable domain from the platform so preview pages cannot read platform cookies. See [Gateway and previews](/en/help/gateway/#preview).
- Temporary gate approval links grant the permissions chosen at creation: reply, cancel, decide, or live preview. They can be regenerated or revoked, and creation, use, and revocation are audited; see [Tracking and audit](/en/help/tracking/#audit).
- Sandbox CDP and noVNC have no application-level authentication and stay on the container or cluster network; users always reach the desktop through Grasp's proxy.

## Before going live {#checklist}

1. `GRASP_DEPLOYMENT_MODE=production`, the first admin was created with an installation code, and `trusted_proxies` matches the real proxy.
2. `GRASP_SECRETS_KEY` is set and backed up; see [Storage and backups](/en/help/storage/#secrets-key).
3. Grasp and the gateway share a long random API key, and the gateway is not exposed to the internet.
4. `public_advertise` uses HTTPS and `mcp_advertise` is reachable from inside sandboxes.
5. Ports such as 8080 and 8899 are open only to the networks that need them; open the SSH gateway port separately when you enable it.
