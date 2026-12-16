# Security policy

Report vulnerabilities privately through GitHub
[Private vulnerability reporting](https://docs.github.com/en/code-security/security-advisories/guidance-on-reporting-and-writing-information-about-vulnerabilities/privately-reporting-a-security-vulnerability)
on [github.com/cocofhu/approving](https://github.com/cocofhu/approving).

Do not disclose suspected vulnerabilities in public issues, pull requests,
discussions, logs, or screenshots.

## Supported versions

Only the latest published release line on GitHub Releases is supported for
security fixes until a longer support matrix is published.

## Response targets

- Acknowledgement: within 3 business days
- Status updates: at least every 7 days while the report remains open
- Coordinated disclosure: agree on a public date after a fix or mitigation is
  available, or after a reasonable remediation window

## Workflow sessions and preview access

Only the initiator and administrators can operate a workflow session.
Other workspace members have read-only access. Administrator actions are
audited. The signed-in preview drawer uses a short-lived, single-use ticket
bound to the account and session. It checks access to the current sandbox.
Treat tickets and session credentials as secrets and keep them out of URLs
in reports, logs and screenshots.

Public workflow approval and preview links stop working after the upgrade.
Restoring a pre-upgrade database can restore old credentials as well. Check
and revoke any remaining links before reopening access after a rollback.
See the [upgrade and rollback guide](docs/dev/workflow-session-upgrade.md).

## Safe harbor

We will not pursue legal action against researchers who:

- make a good-faith effort to avoid privacy violations, service disruption, and
  data destruction;
- do not access or modify data that is not their own beyond what is needed to
  demonstrate the issue;
- report findings promptly through the private channel above and give us a
  reasonable chance to remediate before public disclosure.

## Sandbox data-plane trust boundary (CDP / noVNC)

Unauthenticated Chromium CDP (`:9222`, socat) and noVNC/websockify (`:6080`,
`x11vnc -nopw`) must not be reachable from users or untrusted networks.

- **Users** reach the desktop only through Grasp WebSocket proxies:
  `/sandbox-vnc/:sandboxId/ws` (one desktop per sandbox; app ports are pages
  on it).
  When platform Auth is injected (always on outside local-demo), these require
  a valid session cookie. Auth checks **Session validity only** — it does **not**
  check sandbox or run ownership; any logged-in user who knows the URL can
  connect. The UI does not expose or copy direct `cdp` / `novnc` addresses.
- **session / ide / ssh** may still be published. They use their own passwords
  or SSH keys (`ROOT_PASSWORD` / `SSH_KEY` / IDE password). Direct CDP/noVNC
  is not a substitute.
- **Grasp** can dial private CDP/noVNC directly from the provider network, or
  use the opt-in authenticated gateway TCP transport from outside that network.
  Its local adapter binds loopback only. The gateway resolves the target from
  a known sandbox and declared guest port; client-supplied hosts/URLs and
  browser Origin requests are rejected. v2 transport requires explicit API-key
  authentication even when legacy v1 auth is disabled. Gateway keys stay on
  servers; browser session and preview-origin authorization remain unchanged.
- **Residual risk**: pods on the same cluster / Docker network can still reach
  `:9222` / `:6080`. This change does not add NetworkPolicy.
- **Docker inventory**: already-running containers keep their existing `-p`
  mappings until TTL expiry or Reinstall. Old `host:9222` / `host:6080`
  bookmarks becoming unreachable is an **expected breaking change**.
- **Kubernetes inventory**: existing `*-lb` Services that still list 9222/6080
  stay exposed until gateway **startup reconcile** (`ReconcileOnStartup`),
  `Start`, or `Reinstall` updates `Spec.Ports`. Until that heal completes, old
  bookmarks and untrusted scans may still succeed. After converge, Endpoints
  report ClusterIP DNS for CDP/noVNC; LB Ingress IPs are public ports only.
- Do not rely on traditional VNC 8-character passwords; isolation is by
  publish surface + platform Session, not RFB auth.
