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

## Project and session access

Treat a project as a shared filesystem. Sessions in it may read each other's
files and use the same toolchain. A Git worktree separates edits but does
not isolate untrusted code. Keep workloads with different trust requirements
in separate sandboxes. Treat preview tickets and session credentials as secrets
and keep them out of reports, logs and screenshots.

This release requires a fresh database and separate storage. Keep the
previous deployment's database, files and keys together. Before reopening
access after rollback, review any credentials and links the old version can
restore. See the [deployment and rollback guide](docs/dev/project-release.md).

## Safe harbor

We will not pursue legal action against researchers who:

- make a good-faith effort to avoid privacy violations, service disruption, and
  data destruction;
- do not access or modify data that is not their own beyond what is needed to
  demonstrate the issue;
- report findings promptly through the private channel above and give us a
  reasonable chance to remediate before public disclosure.

## Sandbox data-plane trust boundary (CDP / noVNC)

The sandbox starts Chromium CDP and the VNC WebSocket bridge on loopback.
Keep these services private. They carry browser state and desktop input.

- Browsers use the Grasp desktop endpoint at `/sandbox-vnc/:sandboxId/ws`.
  The desktop handler checks the login session when authentication is
  enabled. It does not enforce a separate sandbox ownership check.
- Runner manages resources. Each project Runtime establishes a separate
  authenticated WebSocket to Grasp. Grasp verifies the pool and allocation
  before opening a stream for a named service on that connection.
- Session and IDE traffic use private Unix sockets inside the sandbox.
  SSH starts on demand. The reference drivers publish no sandbox ports.
  Keep the Grasp host's loopback adapters private as well.
- During a fresh deployment, review older containers and Kubernetes Services
  separately. New registrations leave their port mappings unchanged.
