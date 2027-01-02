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

If the Runner reconnects to a different Gateway replica in the pool, your SSH connection may drop. Reconnect with the same host, port and `sbx-<sandbox-id>` username to return to the original workspace. Grasp checks your access again. Open a new terminal session if the old one disconnected.

For the browser IDE and built-in terminal, reopen both from the same sandbox after a disconnect. Saved files remain in the workspace. The terminal starts a new shell, so check the result of any interrupted command before running it again. Both tools work with the public SSH listener disabled.

Switching workspace tabs keeps the connections open. Closing an IDE or terminal tab with × disconnects only that tab. Leaving the page ends the built-in shell. When you return with the browser’s Back button, the active terminal starts a new shell.

## Admins: enable the gateway {#admin}

Select `ssh-gateway` in the product profile. It is included in `full`, `headless` and `development` and omitted from `minimal`. Products without the plugin omit the local IDE controls and keep public key management, the built-in terminal and the browser IDE. When the plugin is present but the listener is disabled, the SSH keys page shows a notice.

| Setting | Environment variable | Meaning |
| --- | --- | --- |
| `plugins.ssh-gateway.enabled` | `GRASP_SSH_GATEWAY_ENABLED` | Set to `true` to enable; disabled by default |
| `plugins.ssh-gateway.listen` | `GRASP_SSH_GATEWAY_LISTEN` | Listen address; defaults to `:2222` |
| `plugins.ssh-gateway.public_host` | `GRASP_SSH_GATEWAY_PUBLIC_HOST` | Hostname clients connect to; defaults to the browser hostname if unset |
| `plugins.ssh-gateway.public_port` | `GRASP_SSH_GATEWAY_PUBLIC_PORT` | Port clients connect to; set when a port mapping or load balancer translates ports |
| `plugins.ssh-gateway.host_key_path` | `GRASP_SSH_GATEWAY_HOST_KEY_PATH` | Required when enabled. Mount the provisioned host private key read-only. |
| `plugins.ssh-gateway.max_conns` / `plugins.ssh-gateway.max_conns_per_sandbox` | `GRASP_SSH_GATEWAY_MAX_CONNS` / `GRASP_SSH_GATEWAY_MAX_CONNS_PER_SANDBOX` | Global and per-sandbox connection limits; defaults to `200` / `10` |
| `plugins.ssh-gateway.admins_only` | `GRASP_SSH_GATEWAY_ADMINS_ONLY` | Restrict connections to administrator accounts |

Deployment notes:

- **Expose the TCP port**: Docker Compose examples use host networking, so opening the port in the host firewall is sufficient. A Kubernetes Ingress forwards HTTP only; create a `LoadBalancer` or `NodePort` Service such as the commented `grasp-ssh` manifest at the end of `sandbox-gateway/deploy/k8s/stack.example.yaml`. Corporate networks restricted to port 443 may block direct SSH traffic.
- **Persist the host key**: All sandboxes share this single host key so rebuilt or resumed sandboxes never trigger "host key changed" warnings. Store it on a persistent volume (examples use `/data`) and share it across replicas; otherwise clients warn after every redeploy.
- Restart Grasp after changing the listener settings or `admins_only`. At login and during periodic checks, the gateway applies the startup policy to the current account permissions.

## Security notes {#security}

- Project owners can connect to their own sandboxes. An SSH shell can access files across all workspaces in the project. Setting `admins_only` restricts access to admins.
- The gateway terminates and re-establishes the SSH connection, so plaintext session traffic traverses Grasp. Because the platform already holds `root` privileges on every sandbox, the trust boundary does not change.
- Only public-key authentication is accepted. Source IPs failing authentication 20 times within 5 minutes are temporarily rate-limited; unauthenticated handshakes are capped separately (64 total, 8 per source) and never consume authenticated slots.
- Remote forwarding (`-R`), agent forwarding, and X11 forwarding are disabled. Local forwarding (`-L`), SFTP, and the channels required by VS Code and Cursor are supported.
- Restarting Grasp drops active connections; desktop IDEs reconnect automatically.

## Users: first connection {#first-connection}

1. Generate a key pair if you do not already have one: `ssh-keygen -t ed25519`.
2. Open **SSH keys** from the bottom-left account menu and paste the contents of `~/.ssh/id_ed25519.pub` (ed25519, ECDSA, and RSA of at least 2048 bits are supported).
3. Inside a Conversation, click the top-right **info icon**, open **SSH connection**, and select your local IDE. Supported entries include VS Code, Cursor, CodeBuddy, CodeBuddy China, Trae, Trae China, Antigravity, and Codex; the picker remembers your last choice.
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
- If the sandbox was stopped manually, resume it in Grasp before reconnecting.
- **Active IDE connections pause the idle countdown**: An E2B sandbox stays awake with its memory cache intact while any local IDE connection remains open. The Auto-pause row displays "Timer paused" along with the active connection count, and restarts once the last connection closes.
- The info panel displays the environment type, idle countdown, and latest save timestamp, with **Wake** for paused sandboxes. For E2B, project owners can select **Auto-pause** to open project settings and change **Keep sandbox running**. Expand **Details** to inspect recent model activity and workspace path.

## Resource use {#resources}

VS Code and Cursor launch a remote server inside the sandbox consuming roughly 0.5–1.5 GB of RAM (around 2–4 GB for JetBrains), which can compete with the agent for memory on small sandbox templates. When a Docker or Kubernetes sandbox stops, `~/.vscode-server` and `~/.cursor-server` are excluded from the workspace archive and re-download on the next connection.
