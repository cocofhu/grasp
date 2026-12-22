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
2. Add a record in Settings → Repositories (`/settings/repositories`). Enter the clone URL and select a credential matching its protocol and host (public repositories need no credential).
3. Set the default branch and commit identity, then select the repository in a [project or child workspace](/en/guide/workspaces/).

| Repository field | Effect |
| --- | --- |
| Name | Labels the repository in project and workspace pickers. |
| URL | Sets the clone destination and validates credential host and protocol compatibility. |
| Default branch | Prefilled for each repository when you create a project. Clear the field to check out the remote default branch (`HEAD`). |
| Credential | Determines the account used by the sandbox. Revoking or deleting it can cause subsequent runs to fail on clone. |
| Commit name and email | Sets Git commit attribution for that repository. |

## What happens at runtime {#at-runtime}

Creating a project records its repository list, URLs and branches. Existing directories retain their files and edits. For an independent branch, create a child workspace and select a starting point for each repository.

To verify the active branch and commit author in a sandbox terminal, run:

```bash
git status --short --branch
git config --get user.name
git config --get user.email
```

### How access reaches the sandbox {#injection}

The sandbox loads the current credentials and commit identities of bound repositories on startup and recovery. Chats in the same project share the Git environment. Running `git config` or changing branches in a shared directory affects other chats.

- Tokens, SSH private keys, and `known_hosts` are written to `~/.grasp/git-credentials/` with directory mode `700` and file mode `600`. No global token environment variables are injected into the sandbox.
- Git's `credential.helper` and `core.sshCommand` point to a single credential helper, and `gh` / `glab` follow the same rules. Every request resolves to exactly one identity by repository URL: **exact repository URL** match first, then **host** match, then an unscoped SSH key. Failed authentication never falls back to another account.
- SSH requires `known_hosts`; unknown host keys are never accepted automatically. HTTPS token injection is not supported for hosts such as Gitea or Bitbucket—use SSH instead.
- Repositories clone into `<workspace>/<repository-name>/`, and commit name and email are written into each repository's local Git config so multiple repositories in the same sandbox can use distinct signatures.

If a clone fails, verify the URL, credential host and protocol, and repository permissions. After updating a credential, follow the UI prompt to reopen the session or retry initialization.

## Sign in with GitHub {#github-login}

After an administrator enables **Device Flow** on a GitHub OAuth App, configure its Client ID via `github.oauth_client_id` or `GRASP_GITHUB_OAUTH_CLIENT_ID` and restart Grasp. See [Deployment configuration](/en/help/configuration/#other-options).

When adding a `github.com` credential, select **Sign in with GitHub** and enter the displayed verification code on GitHub. The resulting credential can be selected on any repository record. Use **Sign in again** on an existing credential entry to refresh its token without breaking references. For self-hosted GitHub instances, paste a manual token. Organizations that restrict OAuth apps may require administrator approval. Requested scopes are `repo`, `read:org`, and `workflow`; use a fine-grained PAT when you want access limited to a single repository.
