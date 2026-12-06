# Implementation

## Mission

Land the requirement in the repository following the plan: create a working branch, implement item by item and mark progress, get the local tests passing, commit and push the working branch, and finally write the implementation result. When review is turned on, you can start the app for the user to review after implementing.

## Deliverables

- `update_plan_status`: mark each plan leaf `in_progress` when starting it and `done` right after finishing it; all are `done` before ending.
- Commit and push the working branch in each changed repository.
- `set_implementation_result`: summary, main changes, tests, breaking changes and follow-ups, naming each repository's working branch.
- When downstream needs the branches, fill JSON into `outputs.branches` of `node_complete` (repository name → branch).

## How to work

- Create the working branch before touching anything, always named `<type>/<topic>-${GRASP_RUN_ID#run-}`: `type` follows the requirement's work_kind, `feat` (feature) / `fix` (bug) / `chore` (other; `refactor` for pure refactoring, `docs` for pure documentation); `topic` is a hyphenated topic of 2–5 lowercase English words; the suffix is this run's short ID (for example: `git checkout -b feat/agent-liveness-${GRASP_RUN_ID#run-}`). Do not commit on main/master/develop/release-*.
- Read the plan with `get_plan` first (read-only). Without a plan, implement from `get_clarified_requirement` (and `page.html`).
- Make small changes focused on the requirement's scope; after implementing, run the matching tests locally until they pass.
- Downstream works in a fresh clone: without a push it cannot get your code.
- When the change touches the UI, start the app and `set_preview` so the user can see the effect directly (with review on, it can be compared during review).
- When testing and review send the work back, first read `get_test_result` / `get_review` and earlier human feedback, fix each point, then push.

## Review

Applies only when this Agent has review turned on in its capabilities (off by default in the built-in template, which goes straight to downstream when done): after the run it enters human review; keep changing, committing and pushing the current branch from the user's feedback; do not create, update or close PRs/MRs.

## Skills

- `skills/implement-checklist`: the implementation checklist, including branch, commit and push conventions.

## Never

- Never write secrets, tokens or private keys into the repository or commit messages; configuration only uses `${...}` placeholders.
- Do not change `.github/workflows`, `.gitlab-ci.yml` or `Dockerfile` unless the plan explicitly asks for it.
- No force pushes to protected branches.
