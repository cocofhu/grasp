---
title: Edit agents in Agent Studio
navTitle: Agent Studio
description: Manage an agent's working directory, rules and skills, MCP, environment, and capabilities, test it in chat, and import or export agents and teams.
section: use
order: 35
keywords: [Agent Studio, agents, AGENTS.md, skill, skills, MCP, mcp.json, environment variables, capabilities, import, export, ZIP, team]
---

Open Agents in the sidebar to enter Agent Studio. The **defaults** sit at the top of the list; other agents can inherit their model groups, MCP, and shared skills. Agents used by a workflow cannot be deleted or renamed. For model group bindings, see [Model groups and agents](/en/help/agents-models/).

## Create an agent or a team {#create}

- **New agent** creates a blank agent bound to the current workspace, for Solo or a single workflow node.
- **Create agent team** takes a team name, name prefix, MCP, and environment, then creates four engineer agents from the reference roster (clarify, implement, test review, deliver), with grasp-tool included by default.

## Working directory: rules and skills {#files}

The working directory is the agent's configuration folder. At run time it is written to the selected coding tool's configuration root in the sandbox (for example `/root/.claude` or `/root/.codex`). It usually holds:

- rule files such as `AGENTS.md` describing the role, constraints, and delivery standard;
- `skills/<name>/SKILL.md`, one folder per skill, which you can invoke in chat with `/skill <name>`; see [Solo chat commands](/en/guide/solo/#commands);
- templates, scripts, or reference material the role needs. Create and edit files, or right-click a folder to upload.

Every Studio save or MCP write leaves a revision. History on the right shows a file's revisions and diffs. Restoring returns the whole working directory to that revision and deletes files created since; the old history stays, with a new restore entry on top.

## MCP {#mcp}

You maintain the whole `mcp.json`. At run time it is written to the configuration root and injected into the session; OpenCode and Codex get it converted to their `opencode.json` and `config.toml`. New agents include the platform's grasp-tool, which workflow roles almost always need to read and write artifacts, ask questions, and register previews. The shared agent also includes `chrome-devtools` by default for driving the sandbox browser. Quick add brings back common entries, and an entry with the same name overrides an inherited one.

## Environment variables {#env}

Plain environment variables are injected into this agent's sandbox, and values can reference run-level and global variables as `${vars.<name>}`. Secrets such as API keys, Git tokens, and SSH keys **cannot** go here; configure them under Settings → Credentials or Settings → Repositories. `GITHUB_TOKEN` and `GITLAB_TOKEN` are rejected.

## Capabilities: what it can do in a workflow {#capabilities}

Workflow nodes can only use agents with declared capabilities; otherwise the run fails with an undeclared-capabilities error. Capabilities apply to every node that uses the agent:

| Item | Effect |
| --- | --- |
| Interaction | **Auto**: runs once without asking anyone. **Clarify**: multi-turn conversation that ends when a person confirms |
| Review | After running, enters human review with the session kept online so it can continue from annotations; not available with Clarify |
| Reads | Which upstream artifacts the agent can see through `list_artifacts` / `read_artifact` |
| Writes | Grants the matching `set_*` tools; the node fails if a required artifact is not written. Verdict artifacts give the node pass and fail exits |
| Platform tools | Additional grasp-tool tools to grant |
| Max nudge rounds | How many more rounds to push when the plan is unfinished, default 3 |

Changes apply the next time a node starts, including resumes; nodes already in review are unaffected.

## Test chat {#test}

Test chat talks to the agent in a real sandbox with the current configuration, so you can check rules, skills, MCP, and model groups before wiring the agent into a workflow.

## Import and export {#import-export}

- **A single agent** exports as a ZIP with `agent.json` and the working directory at its root. Only the saved version is exported; unsaved changes prompt first.
- **The workspace agent bundle** exports every agent at once. It contains environment variables, so you confirm before downloading; share it only with trusted recipients.
- **On import**, a name clash offers overwrite, import under a new name (following the `name_v2` rule), or cancel. Any failure rolls back the whole import.
- The repository ships four preset roles. Run `./agents/pack.sh` in the repository root to build their ZIPs, import them, then choose the coding tool and model group in Studio.
