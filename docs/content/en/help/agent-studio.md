---
title: Edit agents in Agent Studio
navTitle: Agent Studio
description: Manage an agent's working directory, rules and skills, MCP, environment, and capabilities, test it in chat, and import or export agents and teams.
section: use
order: 35
keywords: [Agent Studio, agents, AGENTS.md, skill, skills, MCP, mcp.json, environment variables, capabilities, import, export, ZIP, team]
---

Open Settings → Agent studio to manage agents. The **defaults** entry sits at the top of the list; other agents can inherit its model groups, MCP servers, and shared skills. Agents referenced by a workflow cannot be deleted or renamed. For model group bindings, see [Model groups and agents](/en/help/agents-models/).

## Create an agent or a team {#create}

- **New agent** creates a blank agent bound to the current workspace for Solo or a single workflow node.
- **Create agent team** takes a team name, name prefix, MCP configuration, and environment variables, then creates four engineer agents from the built-in team template (clarify, implement, test review, deliver) with grasp-tool enabled by default.

## Working directory: rules and skills {#files}

The working directory holds the agent's configuration files. At runtime it is written to the selected coding tool's configuration root inside the sandbox (for example `/root/.claude` or `/root/.codex`). Typical contents include:

- rule files such as `AGENTS.md` describing the role, constraints, and delivery standards;
- `skills/<name>/SKILL.md`, one folder per skill, invoked in chat with `/skill <name>`; see [Solo chat commands](/en/guide/solo/#commands);
- templates, scripts, or reference material required by the role, created or edited inline or uploaded via folder context menu.

Every Studio save or MCP write records a revision. History on the right displays file revisions and diffs. Restoring reverts the entire working directory to that revision and removes files created afterwards while preserving previous history with a new restore entry.

## MCP {#mcp}

You maintain `mcp.json` directly. At runtime it is written to the configuration root and injected into the session; OpenCode and Codex convert it into `opencode.json` and `config.toml` respectively. New agents include the platform's grasp-tool by default, which workflow roles use to read and write artifacts, ask questions, and register previews. The defaults also include `chrome-devtools` for controlling the sandbox browser. Use Quick add to restore common entries, or add a same-named entry to override an inherited one.

## Environment variables {#env}

Plain environment variables are injected into the agent's sandbox, and values can reference run-level and global variables via `${vars.<name>}`. Secrets such as API keys, Git tokens, and SSH keys **cannot** be stored here; configure them under Settings → Credentials or Settings → Repositories. `GITHUB_TOKEN` and `GITLAB_TOKEN` are rejected. Store the logins, API keys, config files and SSH keys an Agent needs for its work as [Agent credentials](/en/help/agent-credentials/): they are encrypted, taken on demand, and every use is recorded.

## Capabilities: workflow permissions {#capabilities}

Workflow nodes can only run agents with declared capabilities; otherwise the run fails with an undeclared-capabilities error. Capabilities apply to every node referencing the agent:

| Item | Effect |
| --- | --- |
| Interaction | **Auto**: runs to completion without human prompts. **Clarify**: multi-turn dialogue that ends upon human confirmation |
| Review | After execution, enters human review with the session kept online for annotation-driven revisions; cannot be combined with Clarify |
| Reads | Upstream artifacts accessible to the agent through `list_artifacts` / `read_artifact` |
| Writes | Grants the matching `set_*` tools; omitting a required artifact fails the node. Verdict artifacts give the node pass and fail outlets |
| Platform tools | Additional grasp-tool capabilities to grant. **Use credentials** grants `list_credentials`, `use_credential` and `get_totp`, so the node can take shared [Agent credentials](/en/help/agent-credentials/#use); not granted by default |
| Max nudge rounds | Maximum follow-up prompts when a plan remains unfinished; defaults to 3 |

Changes take effect the next time a node starts (including resumes); nodes already in review are unaffected.

## Test chat {#test}

Test chat connects to the agent in a real sandbox using the current configuration so you can verify rules, skills, MCP servers, and model groups before wiring the agent into a workflow.

## Import and export {#import-export}

- **A single agent** exports as a ZIP with `agent.json` and the working directory at its root. Only the saved revision is exported; unsaved changes trigger a prompt first.
- **The workspace agent bundle** exports every agent at once. Because it includes environment variables, a confirmation dialog appears before download; share it only with trusted recipients.
- **On import**, name collisions offer overwrite, rename (following the `name_v2` convention), or cancel. Any failure rolls back the entire import.
- The repository ships four preset roles. Run `./agents/pack.sh` in the repository root to generate their ZIPs, import them, and assign a coding tool and model group in Studio.
