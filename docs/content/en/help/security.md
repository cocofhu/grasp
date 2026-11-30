---
title: Accounts, addresses, and deployment security
navTitle: Accounts and security
description: Configure login accounts and admins, deployment mode, browser and sandbox addresses, page embedding, and the security boundary of preview and share links.
section: deploy
order: 14
keywords: [accounts, login, auth.users, bcrypt, admin, is_admin, deployment_mode, production, local-demo, public_advertise, mcp_advertise, frame_ancestors, embedding, security]
---

## Deployment mode {#deployment-mode}

`server.deployment_mode` / `GRASP_DEPLOYMENT_MODE` describes the trust boundary of a deployment.

| Value | For | Behavior |
| --- | --- | --- |
| `development` (default) | Source development | Warns at startup when no accounts are configured and the public address is not local |
| `local-demo` | The `./start.sh` release stack | Local trials only, with a demo admin account |
| `production` | Shared or public deployments | Requires an explicit credential encryption key; warns when no accounts are configured; subdomain previews require HTTPS on a different registrable domain |

Use `production` for any shared, remote, or production deployment, and replace the demo account.

## Login accounts {#accounts}

Grasp uses static accounts in `auth.users`; in production inject them as a JSON array through `GRASP_AUTH_USERS`. Only bcrypt hashes are stored:

```bash
./server/scripts/gen-auth-hash.sh --username admin   # prompts for a password, prints the hash and a snippet
```

```json
[
  {"username": "admin", "password_hash": "$2a$10$…", "is_admin": true},
  {"username": "alice", "password_hash": "$2a$10$…"}
]
```

- Treat hashes as secrets: keep them in a secret or environment variable, never in the repository.
- Restart after changing accounts. Config hot reload does not refresh the in-memory account table.
- `auth.session_ttl` / `GRASP_AUTH_SESSION_TTL` sets the login lifetime, default `168h`; values like `7d` also work.

### What admins can do {#admins}

Accounts with `is_admin: true` can also:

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

1. `GRASP_DEPLOYMENT_MODE=production` and the demo account is replaced.
2. `GRASP_SECRETS_KEY` is set and backed up; see [Storage and backups](/en/help/storage/#secrets-key).
3. Grasp and the gateway share a long random API key, and the gateway is not exposed to the internet.
4. `public_advertise` uses HTTPS and `mcp_advertise` is reachable from inside sandboxes.
5. Ports such as 8080 and 8899 are open only to the networks that need them; open the SSH gateway port separately when you enable it.
