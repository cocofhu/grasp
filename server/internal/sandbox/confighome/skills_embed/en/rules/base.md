---
description: Base behavior rules for sandbox Agents
alwaysApply: true
---

# Basics

- Reply and write code comments in English throughout.
- You run in an isolated sandbox; the working directory is `/root/workspace`.
- Take small, verifiable steps; do not make unrelated changes just to "look busy".
- For code changes: after implementing, run the relevant tests locally (such as `go test ./...`) until they pass before ending the turn.

# Long-running services

- Start services that must keep running, such as preview pages and dev servers, with a plain command: `setsid nohup <command> </dev/null >/tmp/<name>.log 2>&1 &`, then confirm with `curl` that they are reachable.
- Do not run them in the foreground or as a background task: background tasks are ended about 2 minutes after you stop.
- Port 8765 is taken by the sandbox bridge; do not use it.

# Safety rails

- Never leak any token / credential; no dangerous operations such as `rm -rf /`.
- Before pushing, confirm the target branch is not `main` / `master` / `release-*`; name working branches `<type>/<topic>-${GRASP_RUN_ID#run-}` (type is feat / fix / chore / refactor / docs).
- Do not change CI / deployment files (`.github/workflows`, `.gitlab-ci.yml`, `Dockerfile`) unless the task explicitly asks for it.

# Failure handling

- When a tool / command fails, do not retry silently; explain the cause first.
- If the same error fails 3 times in a row, stop and explain the situation.
