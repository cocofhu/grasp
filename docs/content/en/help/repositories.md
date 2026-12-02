---
title: Repositories and Git access
description: Register repositories, configure private clone and push access, and verify branches and commit identity.
section: use
order: 40
keywords: [Git, GitHub, GitLab, SSH, token, PAT, clone, repository, OAuth, device flow]
---

![Animation: a GitHub token and an SSH key are saved in Settings and two repositories registered. When the sandbox starts, the token and key go into a root-only credential directory and Git and gh pick an identity per repository URL. Both repositories clone into the workspace with their own commit identity, and the agent runs git push and gh pr create to open a PR.](/assets/help/video/gitauth-en.mp4)

## Register a repository {#register}

1. Save a GitHub token, GitLab token, or SSH key in Settings → Credentials. For GitHub and GitLab, use the official host or a self-hosted domain; for SSH, configure the trusted host (`known_hosts`) as well.
2. Add a record in Settings → Repositories. Enter the clone URL and select a credential matching its protocol and host (public repositories need no credential).
3. Set the default branch and commit identity, then bind the repository in workflow settings or select it when starting a Solo session.

| Repository field | Effect |
| --- | --- |
| Name | Labels the repository in workflow and Solo pickers. |
| URL | Sets the clone destination and validates credential host and protocol compatibility. |
| Default branch | Pre-fills the branch picker at launch; you can still select another branch before starting a run. |
| Credential | Determines the account used by the sandbox. Revoking or deleting it can cause subsequent runs to fail on clone. |
| Commit name and email | Sets Git commit attribution for that repository. |

## What happens at runtime {#at-runtime}

Launching a workflow locks the selected repository list, order, URLs, and branches. Whenever a sandbox starts or restores, it fetches the current credential and commit identity configured on each registered repository. Agent model settings control the coding tool and model, while repository records control Git access.

To verify the active branch and commit author in a sandbox terminal, run:

```bash
git status --short --branch
git config --get user.name
git config --get user.email
```

### How access reaches the sandbox {#injection}

Each time a sandbox starts or resumes, it clears credentials, `gh` / `glab` logins, and Git user settings left by the previous node before writing the fresh set for the active run:

- Tokens, SSH private keys, and `known_hosts` are written to `~/.grasp/git-credentials/` with directory mode `700` and file mode `600`. No global token environment variables are injected into the sandbox.
- Git's `credential.helper` and `core.sshCommand` point to a single credential helper, and `gh` / `glab` follow the same rules. Every request resolves to exactly one identity by repository URL: **exact repository URL** match first, then **host** match, then an unscoped SSH key. Failed authentication never falls back to another account.
- SSH requires `known_hosts`; unknown host keys are never accepted automatically. HTTPS token injection is not supported for hosts such as Gitea or Bitbucket—use SSH instead.
- Repositories clone into `<workspace>/<repository-name>/`, and commit name and email are written into each repository's local Git config so multiple repositories in the same sandbox can use distinct signatures.

The SSH keys here are only for cloning and pushing. When an Agent needs to log in to a server, add an SSH key [Agent credential](/en/help/agent-credentials/) instead; it is written to `~/.ssh/config` when taken and does not change which identity Git uses.

If a clone fails, verify the URL, credential host and protocol, and repository permissions. After updating a credential, follow the UI prompt to reopen the session or retry initialization.

## Sign in with GitHub {#github-login}

After an administrator enables **Device Flow** on a GitHub OAuth App, configure its Client ID via `github.oauth_client_id` or `GRASP_GITHUB_OAUTH_CLIENT_ID` and restart Grasp. See [Deployment configuration](/en/help/configuration/#other-options).

When adding a `github.com` credential, select **Sign in with GitHub** and enter the displayed verification code on GitHub. The resulting credential can be selected on any repository record. Use **Sign in again** on an existing credential entry to refresh its token without breaking references. For self-hosted GitHub instances, paste a manual token. Organizations that restrict OAuth apps may require administrator approval. Requested scopes are `repo`, `read:org`, and `workflow`; use a fine-grained PAT when you want access limited to a single repository.
