---
name: git
description: git clone/push and merge requests in the sandbox (GitLab glab / GitHub gh; shared credentials for HTTPS and SSH)
---

# Git guide

Git authorization belongs to the repository: each repository picks its own credential and commit identity under "Settings → Repositories", and they apply only to that repository's address. Tokens, SSH private keys and known_hosts are injected as restricted files, and the Git credential helper and the gh/glab configuration pick them by repository address; there is no global token environment variable in the sandbox. The commit user name and email are already written into each repository's `git config`; do not change them.

A repository without a credential can only be accessed anonymously; a failed authentication does not fall back to another account. SSH needs known_hosts to be configured; accept-new is not allowed.

HTTPS on Gitea/Bitbucket and similar does not support token injection; use SSH instead.

## Working branch + push

The branch name is always `<type>/<topic>-<short run ID>`: `type` follows the requirement's work_kind, `feat` (feature) / `fix` (bug) / `chore` (other; `refactor` for pure refactoring, `docs` for pure documentation); `topic` is a hyphenated topic of 2–5 lowercase English words; the short run ID is `${GRASP_RUN_ID#run-}`.

```bash
cd /root/workspace/<name>
git checkout -b feat/<topic>-${GRASP_RUN_ID#run-}
# ... implement the change, get the tests passing ...
git add <changed files>   # name the files; no git add -A / git add .
git commit -m "<semantic commit message>"
git push -u origin HEAD
```

## Merge requests (MR/PR) by hosting provider

The `submit_mr` steps follow DefaultMRContract: **resolve conflicts → push the source branch → list open → create (only when none is open) → handle idempotent errors → list merged/view → `node_complete(outputs.mr_url)`**.

Choosing the tool (by the remote host and the Host of the repository's credential, not by whether a token exists or by polling CLIs):

- **GitLab** (gitlab.com, or the Host of the repository's GitLab credential) → `glab`
- **GitHub** (github.com, or the Host of the repository's GitHub credential, including GHE) → `gh pr`
- **No match** (such as Gitea) → automatic MR creation is not supported: still resolve conflicts and `git push`, then `node_complete(status=failed)`; the summary must say "conflicts resolved" and "source branch pushed", and give the MR/CLI/provider reason

### Idempotent loop (symmetric for gh / glab)

1. **List open first**: an open MR/PR from the same source to the same target → reuse its web URL, skip create, `node_complete(status=success, outputs.mr_url=that URL)`.
2. **Create only when none is open**: `glab mr create` / `gh pr create`.
3. **A non-zero create must not fail right away**: if the output says `already exists` / `No commits between` / no diff, or similar, query open or merged ones; if one can be reused, report success and fill in its URL.
4. **Already merged, no new commits**: prefer filling in the merged MR/PR's URL; when no URL can be found, success with an empty `mr_url` is still allowed, with a summary saying it is merged / has no new commits.
5. **No history and already in sync**: no open or merged MR/PR and no diff between source and target → success with an empty `mr_url` is allowed, with the reason in the summary.
6. **Still failed**: only for a closed, unmerged one that cannot be recreated; for failed pushes, authentication/permission failures, unresolved conflicts, a missing CLI, an unsupported provider, and other non-idempotent creation errors.

```bash
# GitLab — list-first, then create; on idempotent error query merged
glab mr list --source-branch "$(git rev-parse --abbrev-ref HEAD)" --target-branch <target> --state opened
# if open hit: reuse URL, skip create
glab mr create --fill --yes --source-branch "$(git rev-parse --abbrev-ref HEAD)" --target-branch <target>
# if create fails with already exists / No commits between / no diff:
glab mr list --source-branch "$(git rev-parse --abbrev-ref HEAD)" --target-branch <target> --state merged

# GitHub — same order
gh pr list --base <target> --head "$(git rev-parse --abbrev-ref HEAD)" --state open
# if open hit: reuse URL, skip create
gh pr create --fill --base <target> --head "$(git rev-parse --abbrev-ref HEAD)"
# if create fails with already exists / No commits between / no diff:
gh pr list --base <target> --head "$(git rev-parse --abbrev-ref HEAD)" --state merged
# or: gh pr view <n> --json url,state
```

On success, write the merge request's web URL (including GitHub PRs) into `outputs.mr_url` (the field name stays). On the idempotent success paths an empty `mr_url` is allowed (merged but not found / no history and in sync). The matching CLI (`glab` / `gh`) must be preinstalled, and the repository settings must pick a credential that matches the remote Host.

> The platform's optional `detect_push` + `create_mr` path is still GitLab-only in this iteration; GitHub relies on the Agent's `gh`, and the platform does not create PRs for it.

## Notes

- Push only to working branches named as above; never touch `main` / protected branches.
- Do not change `.github/workflows` / `.gitlab-ci.yml` / `Dockerfile` unless the task explicitly asks for it.
- When a command fails, surface the cause first and do not retry silently; but for idempotent create errors, follow the loop above and query before reporting.
