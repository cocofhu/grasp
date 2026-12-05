---
name: git-mr
description: The delivery Agent's conventions and checks for merging the target branch and MR/PRs (no credentials)
---

# Git / MR checklist

This skill adds the delivery Agent's version control conventions for a multi-repository workspace. Credentials are injected by the runtime environment or Agent Studio and must **never** be written into a repository or this Agent's directory.

## Workspace layout

- The workspace root is usually not a git repository; each repository is at `/root/workspace/<name>/`
- `cd` into each changed repository's directory before running git commands in it
- Several repositories may use the same working branch name, but each must be pushed

## Recommended flow

1. In the target repository, `git fetch origin` and switch to the working branch the upstream implementation pushed (`git checkout <working branch>`); do not commit on `main` / protected branches
2. Confirm the working branch is on the remote: `git status` and `git log origin/<working branch>..HEAD` show no unpushed commits; if there are some, `git push -u origin HEAD`
3. Align with the target branch: after `git fetch origin <target branch>`, merge it into the working branch (merge or rebase both work), resolve conflicts one by one, then commit and push
4. Create or reuse the merge request:
   - GitLab (the remote is gitlab.com or the `GITLAB_URL` host): first `glab mr list --source-branch <source> --target-branch <target> --state opened` for an existing one, and reuse it on a hit; otherwise `glab mr create --source-branch <source> --target-branch <target> --fill --yes`
   - GitHub (the remote is github.com or the `GITHUB_URL` host): first `gh pr list --base <target> --head <source> --state open`, otherwise `gh pr create --base <target> --head <source> --fill`
   - When create reports already exists / No commits between or a similar idempotent error, do not fail right away: query open or merged ones and report truthfully
   - When the provider does not support automatic creation, do not pretend one was created
5. Call `set_merge_request` with one entry per changed repository: `repo`, `sourceBranch`, `targetBranch`, `provider` (github|gitlab|other), `state`, `url`, `note`
   - A newly created one is `state=created`, a reused open one is `state=reused`, and one already merged into the target branch is `state=merged`
   - When the provider does not support automatic creation or a conflict cannot be resolved mechanically, `state=unsupported`, `url` may be omitted, and `note` gives the reason and how to do it manually

## Checks

- [ ] Every changed repository has the target branch merged in and is pushed to the remote working branch
- [ ] Every changed repository has a created or reused MR/PR, recorded in `set_merge_request`
- [ ] Entries whose `state` is not `unsupported` have a real `url`
- [ ] Commit messages contain no secrets, tokens, private keys or real `.env` values
- [ ] No ACP/Git credentials, tokens or private keys are written into `agents/`, business source or any plain-text file; configuration only allows `${...}` placeholder templates
- [ ] When a push fails, surface the cause first instead of hiding it with silent retries

## Never

- **No secrets in the repository**: never write `GITLAB_TOKEN`, `GITHUB_TOKEN`, SSH private keys, ACP keys and so on into a repository
- Do not force push to main/master; do not skip hooks unless the task explicitly asks for it
- Do not change business code; conflict resolution is mechanical merging only
