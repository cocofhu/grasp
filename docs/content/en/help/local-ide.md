---
title: Open sandboxes from a local IDE
navTitle: Local IDE
description: Enable the SSH gateway, register a public key, and connect from a desktop IDE or terminal.
section: use
order: 60
keywords: [SSH, Remote-SSH, IDE, 2222, public key]
---

With the built-in SSH gateway enabled, you can connect to any sandbox—whether E2B, Docker, or Kubernetes—directly from VS Code, Cursor (Remote-SSH), or a local terminal. Only the IDE and the OS built-in OpenSSH client are required.

![Animation: a local IDE connects to the SSH gateway as sbx-<id>; the gateway checks the registered key and logs into the sandbox sshd as root.](/assets/help/video/ssh-en.mp4)

The SSH username identifies the target sandbox: `sbx-<sandbox-id>`. The gateway authenticates the public key registered in Grasp and then opens a `root` session into the sandbox. Public keys remain in Grasp and are never written into sandboxes; deleting a key immediately terminates active connections using it.

## Admins: enable the gateway {#admin}

| Setting | Environment variable | Meaning |
| --- | --- | --- |
| `ssh_gateway.enabled` | `GRASP_SSH_GATEWAY_ENABLED` | Set to `true` to enable; disabled by default |
| `ssh_gateway.listen` | `GRASP_SSH_GATEWAY_LISTEN` | Listen address; defaults to `:2222` |
| `ssh_gateway.public_host` | `GRASP_SSH_GATEWAY_PUBLIC_HOST` | Hostname clients connect to; defaults to the browser hostname if unset |
| `ssh_gateway.public_port` | `GRASP_SSH_GATEWAY_PUBLIC_PORT` | Port clients connect to; set when a port mapping or load balancer translates ports |
| `ssh_gateway.host_key_path` | `GRASP_SSH_GATEWAY_HOST_KEY_PATH` | Gateway host private key path; generated automatically on first start |
| `ssh_gateway.max_conns` / `ssh_gateway.max_conns_per_sandbox` | `GRASP_SSH_GATEWAY_MAX_CONNS` / `GRASP_SSH_GATEWAY_MAX_CONNS_PER_SANDBOX` | Global and per-sandbox connection limits; defaults to `200` / `10` |
| `ssh_gateway.admins_only` | `GRASP_SSH_GATEWAY_ADMINS_ONLY` | Restrict connections to administrator accounts |

Deployment notes:

- **Expose the TCP port**: Docker Compose examples use host networking, so opening the port in the host firewall is sufficient. A Kubernetes Ingress forwards HTTP only; create a `LoadBalancer` or `NodePort` Service such as the commented `grasp-ssh` manifest at the end of `sandbox-gateway/deploy/k8s/stack.example.yaml`. Corporate networks restricted to port 443 may block direct SSH traffic.
- **Persist the host key**: All sandboxes share this single host key so rebuilt or resumed sandboxes never trigger "host key changed" warnings. Store it on a persistent volume (examples use `/data`) and share it across replicas; otherwise clients warn after every redeploy.
- **Startup-only configuration**: Restart Grasp after modifying any SSH gateway setting.

## Security notes {#security}

- Owners of Solo sessions and session-backed workflow runs may connect to their own sandboxes. When an API key starts a run, the key's creator owns the session. Admins may connect to any sandbox. SSH connections to workflow sessions are recorded in the run's audit log. Missing and unauthorized sandboxes return identical errors. Active connections close within one minute when a session is deleted or reassigned or when an account is removed, and immediately when a key is deleted. Setting `admins_only` restricts all access to admins.
- The gateway terminates and re-establishes the SSH connection, so plaintext session traffic traverses Grasp. Because the platform already holds `root` privileges on every sandbox, the trust boundary does not change.
- Only public-key authentication is accepted. Source IPs failing authentication 20 times within 5 minutes are temporarily rate-limited; unauthenticated handshakes are capped separately (64 total, 8 per source) and never consume authenticated slots.
- Remote forwarding (`-R`), agent forwarding, and X11 forwarding are disabled. Local forwarding (`-L`), SFTP, and the channels required by VS Code and Cursor are supported.
- Restarting Grasp drops active connections; desktop IDEs reconnect automatically.

## Users: first connection {#first-connection}

1. Generate a key pair if you do not already have one: `ssh-keygen -t ed25519`.
2. Open **SSH keys** from the bottom-left account menu and paste the contents of `~/.ssh/id_ed25519.pub` (ed25519, ECDSA, and RSA of at least 2048 bits are supported).
3. Inside a Solo session, click the top-right **info icon**, open **SSH connection**, and select your local IDE. Supported entries include VS Code, Cursor, CodeBuddy, CodeBuddy China, Trae, Trae China, Antigravity, and Codex; the picker remembers your last choice.
4. Accept the browser prompt to launch the desktop app and the IDE's initial remote folder confirmation. The IDE connects to `sbx-12@grasp.example.com:2222` and opens `/root/workspace` directly without modifying `~/.ssh/config`.

| IDE | How it opens |
| --- | --- |
| VS Code | Requires the Remote - SSH extension |
| Cursor | Install Cursor's Remote SSH extension when prompted on first use |
| CodeBuddy / Trae | Built-in Remote-SSH; International and China editions are distinct apps listed separately |
| Antigravity / Codex | Opens `/root/workspace` through each app's Remote-SSH link |

**SSH connection details** at the bottom of the menu displays the username, host, port, workspace path, and a ready-to-run terminal command (such as `ssh -p 2222 sbx-12@grasp.example.com`). To use a short alias like `ssh grasp`, append the optional snippet from the dialog to `~/.ssh/config`:

```
Host grasp
  HostName grasp.example.com
  Port 2222
  ServerAliveInterval 30
```

One workstation can attach to multiple sandboxes concurrently in separate IDE windows.

## Connections and sandbox state {#sandbox-state}

- **Paused E2B sandboxes** wake automatically on SSH connect, which can take tens of seconds. VS Code defaults to a 15-second timeout; raise `remote.SSH.connectTimeout` to `60` if connections time out while waking.
- **Manually stopped or closed sessions** are not woken over SSH. The terminal prints the reason (for example that the session was stopped manually); resume the session in Grasp first.
- **Active IDE connections pause the idle countdown**: An E2B sandbox stays awake with its memory cache intact while any local IDE connection remains open. The Auto-pause row displays "Timer paused" along with the active connection count, and restarts once the last connection closes.
- The info panel displays the environment type, idle countdown, and latest save timestamp, along with **Save and stop**, **Wake**, **Resume**, and **Keep running** controls. Expand **Details** to inspect recent model activity and workspace path.

## Resource use {#resources}

VS Code and Cursor launch a remote server inside the sandbox consuming roughly 0.5–1.5 GB of RAM (around 2–4 GB for JetBrains), which can compete with the agent for memory on small sandbox templates. When a Docker or Kubernetes sandbox stops, `~/.vscode-server` and `~/.cursor-server` are excluded from the workspace archive and re-download on the next connection.
