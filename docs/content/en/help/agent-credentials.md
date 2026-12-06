---
title: Credentials for Agents
navTitle: Agent credentials
description: Store logins, API keys, config files and SSH keys that Agents take on demand, and review every use and the security boundary.
section: use
order: 42
keywords: [Agent credentials, login, password, API key, token, kubeconfig, config file, SSH, private key, TOTP, use_credential, list_credentials, get_totp, personal credential, audit]
---

Agent credentials are the secrets an Agent needs **for its work**: a login for an admin console, an API key for a third-party service, a config file such as `kubeconfig`, or an SSH key for a server. They are kept apart from the credentials the platform itself uses: accounts for coding tools and models are covered in [Model groups and agents](/en/help/agents-models/#credentials), and clone and push access in [Repositories and Git access](/en/help/repositories/).

Agent credentials are not written into a sandbox when it starts. An Agent takes one through `grasp-tool` when it needs it; only then does the platform write it into the current sandbox, and every use is recorded.

## Add a credential {#create}

In **Settings → Credentials**, choose **Add → Add Agent credential**, or use **Add Agent credential** in the **Agent credentials** block of the list. Pick a type and fill in:

| Type | Required | Optional |
| --- | --- | --- |
| Login | Sign-in URL, username, password | TOTP secret (Base32 or an `otpauth://` link) |
| API key / token | Environment variable, value | Hosts it is used for (informational) |
| Config file | Path to write, file content (text, up to 256 KB) | — |
| SSH key | Host, login user, private key | Port, key passphrase, `known_hosts` |

Each credential can also carry a **usage note**, for example "Staging only. Do not change account settings". Agents see it when they list and take credentials.

- A config file path must start with `~/` and cannot be in the workspace, `~/.ssh` or `~/.grasp`.
- Once saved, passwords, keys, file contents and private keys are write-only; the page only shows whether they are set. When editing, leave a field blank to keep its value; the TOTP secret and key passphrase can be removed with **Delete the saved value**.
- Names must be unique within the same owner, ignoring case.

## Owner: shared or only me {#scope}

The owner is chosen at creation and cannot change:

| Owner | Who sees it | Who can take it |
| --- | --- | --- |
| Shared with workspace | Every member | Every member's Solo sessions, and workflow nodes granted **Use credentials** |
| Only me | Only you | Only your Solo sessions; workflow nodes cannot |

Workflow runs do not record who started them, so they can only use shared credentials.

## How Agents take a credential {#use}

`grasp-tool` provides three tools:

| Tool | What it does |
| --- | --- |
| `list_credentials` | Lists the credentials this session may use: name, type, usage note and non-secret fields (sign-in URL, username, environment variable, path, host). No secret is included |
| `use_credential(id)` | Writes the credential into the current sandbox and returns only file locations and usage, never the secret |
| `get_totp(id)` | Computes the current 6-digit code of a login with a TOTP secret; the TOTP secret never enters the sandbox |

Solo sessions always have these tools. Workflow nodes need **Use credentials** in the Agent's capabilities; see [Agent Studio](/en/help/agent-studio/#capabilities).

`use_credential` writes each type to the location below, always with mode `600`:

| Type | Location in the sandbox | How the Agent uses it |
| --- | --- | --- |
| API key | `~/.grasp/credentials/<id>.env` | `source` it before the command that needs it, so only that command reads it |
| Login | `~/.grasp/credentials/<id>.json` | Read the password from the file and type it into the sign-in form |
| Config file | The path you entered | Use it directly; an existing file is first backed up as `<path>.grasp-bak` |
| SSH key | `~/.ssh/grasp_<id>`, plus `Host grasp-<id>` at the top of `~/.ssh/config` | `ssh grasp-<id>`; `scp`, `rsync` and `git` use the same alias |

A passphrase-protected SSH key is written without its passphrase, so the Agent never types it. With `known_hosts` set, host keys are checked strictly; without it, the first connection is trusted.

After one use, later turns in the same session (or the same workflow sandbox) do not need to take it again. `list_credentials` marks placed credentials with `inSandbox`.

## @ a credential in a chat {#mention}

In a Solo or workflow chat, type `@` and switch to the **Credentials** tab, or choose **+ → Reference a credential**, to say which credential to use this time. The reference gives the Agent the credential's name, type, usage note and how to take it, never a secret. Without an @, the Agent can still find usable credentials with `list_credentials`. Workflow chats can only @ shared credentials. On a phone or other narrow screen the type bar has no room for a **Credentials** tab: search for the credential by name under **All**, or choose **+ → Reference a credential** to open the credential list directly. More in [@ references](/en/guide/concepts/#references).

## Change, disable and delete {#reclaim}

These take the files back right away from every running sandbox that holds the credential:

- changing the secret, the TOTP secret or a non-secret field (such as the path, host or environment variable);
- disabling, revoking, clearing or deleting the credential.

Taking back removes the written files and the matching entry in `~/.ssh/config`, and restores an original config file that was backed up. The Agent must call `use_credential` again to get the new content. Renaming or editing the usage note does not take anything back.

A sandbox that was not running at the time (an E2B pause keeps its disk), or where taking back failed, is cleaned up the next time it runs, before the Agent continues. Docker and Kubernetes do not archive the home directory with the workspace, so the files are already gone when they resume.

## Usage history {#uses}

Every `use_credential` and `get_totp` call records an audit event `credential.use` with the session or run, the node, the user of the session and the credential name, never the secret. Choose **Usage** on a credential row to see the latest 20 uses; the full record is in [Tracking and audit](/en/help/tracking/#audit).

## Security boundary {#security}

- Credentials are stored encrypted; see the master key in [Storage and backup](/en/help/storage/#secrets-key).
- Before a use, the secret is not in the sandbox. The write goes through SSH standard input, never a command line, and the tool result returns paths, not secrets.
- After a use, the secret is in a plain sandbox file, and code the Agent runs can read it. If the Agent reads the file, a prompt injection could talk it into sending the secret out.
- The platform replaces registered secrets with `[REDACTED:<credential name>]` in Agent replies, tool call records, the timeline and audit logs; multi-line values (keys, config files) are also matched by their longer lines. Values shorter than 8 characters are not masked, so ordinary text is left alone. Reading the file yourself in a terminal is not affected.
- Give Agents their own least-privileged account or short-lived token, keep separate credentials per environment, write the limits in the usage note, and disable or delete credentials you no longer need.
