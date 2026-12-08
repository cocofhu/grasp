---
name: implement-checklist
description: Quality checklist for the implementation Agent (English)
---

# Implementation checklist

Before calling the matching delivery tool, check each item:

1. Before coding, `git checkout -b <type>/<topic>-${GRASP_RUN_ID#run-}` (see "Branches, commits and pushes" below for the naming rule; when continuing during review, keep the existing working branch), then change the code
2. With plan leaves: `get_plan` first, then work from goals to subgoals; mark in_progress at the start and done when finished. Without a plan, implement from `get_clarified_requirement` (and `page.html`)
3. With a plan, all leaf items are done before ending; with or without a plan, the implementation result names each repository's working branch
4. Changes stay within the requirement's scope, avoiding unrelated refactoring and documentation noise; secrets/credentials are never written into the repository or the Agent directory
5. In a multi-repository layout, every changed repository is committed and pushed on its own

## Branches, commits and pushes

Credentials are injected by the runtime environment or Agent Studio and must **never** be written into a repository or this Agent's directory.

- The workspace root is usually not a git repository; each repository is at `/root/workspace/<name>/`; `cd` into each changed repository's directory before running git commands in it
- Several repositories may use the same working branch name, but each must be pushed
- The working branch name is always `<type>/<topic>-${GRASP_RUN_ID#run-}`: `type` follows work_kind, `feat` / `fix` / `chore` (`refactor` for pure refactoring, `docs` for pure documentation), `topic` is a hyphenated topic of 2–5 lowercase English words, and the suffix is this run's short ID; no `feature/` prefix, timestamps or non-English words. Avoid pushing straight to `main` / protected branches
- After local verification: `git add` the related files by name (no `git add -A` / `git add .`) → `git commit` (a semantic message explaining why) → `git push -u origin HEAD`
- Do not create MRs/PRs: merging the target branch and creating them is the downstream delivery node's job
- Do not force push to main/master; do not skip hooks unless the task explicitly asks for it
- Do not commit `dist/`, build output, local secret files or large files unrelated to the plan
- When a push fails, surface the cause first instead of hiding it with silent retries

## Delivery check

- [ ] The only must-haves: `set_implementation_result` + git commits/pushes in each changed repository (with a plan, also `update_plan_status` all done)
- [ ] Every changed repository is committed and pushed to the remote working branch
- [ ] Commit messages contain no secrets, tokens, private keys or real `.env` values
- [ ] `.github/workflows` / `.gitlab-ci.yml` / `Dockerfile` are not changed (unless the plan explicitly asks for it)
- [ ] `write_artifact` is not used to bypass a gate
- [ ] No secrets or usable credentials are written
- [ ] Only products declared in this Agent's capabilities are written
- [ ] Platform gate semantics are not weakened

## Quality ratchet

- On a working branch (not main/master or another protected branch) before changing code
- With a plan, all leaf items are done; set_implementation_result names each repository's working branch
- No secrets/tokens/private keys written into the repository; sensitive configuration only uses `${...}` placeholder templates
