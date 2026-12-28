---
title: Edit agents in Agent Studio
navTitle: Agent Studio
description: Manage an agent's working directory, rules and skills, MCP, environment, and capabilities, and import or export agents and teams.
section: use
order: 35
keywords: [Agent Studio, agents, AGENTS.md, skill, skills, MCP, mcp.json, environment variables, capabilities, import, export, ZIP, team]
---

Open Settings → Agent Studio to manage agents. The shared settings at the top of the list cover files, MCP servers and environment variables. Each agent has its own model groups. See [Model groups and agents](/en/help/agents-models/).

## Create an agent or a team {#create}

- **New agent** lets you configure a role, models, services and tool grants.

## Working directory: rules and skills {#files}

Each chat has its own tool configuration directory in the sandbox. Studio manages agent configuration files. Project files stay in the workspace selected for the chat. Typical configuration files include the following.

- rule files such as `AGENTS.md` describing the role, constraints, and delivery standards;
- `skills/<name>/SKILL.md`, one folder per skill, invoked in chat with `/skill <name>`; see [Chat commands](/en/guide/conversations/#commands);
- templates, scripts, or reference material required by the role, created or edited inline or uploaded via folder context menu.

Every Studio save or MCP write records a revision. History on the right displays file revisions and diffs. Restoring reverts the entire working directory to that revision and removes files created afterwards while preserving previous history with a new restore entry.

## MCP {#mcp}

Manage the agent's servers in `mcp.json`. OpenCode and Codex use `opencode.json` and `config.toml` respectively. Quick add includes presets such as `grasp-tool`. Check inherited settings and local overrides.

For the tools `grasp-tool` provides and when they are available, see the [built-in MCP tool catalog](/en/help/grasp-tool/).

## Environment variables {#env}

Keep only ordinary values in the agent environment. Manage API keys, Git tokens and SSH keys in Settings → Credentials or Settings → Repositories.

## Grant platform tools {#capabilities}

After adding `grasp-tool`, select only the tools the agent needs. An empty grant list gives no platform tools.

- An artifact reviewer might use `list_artifacts` and `get_artifact`. Granting `send_artifact` also lets the assistant attach a workspace file or a specific saved revision to this conversation.
- Grant [`agent_handoff`](/en/help/grasp-tool/#handoff) to let an agent queue tasks in existing chats or start new ones by agent name without further confirmation. Sharing artifact versions also requires `share_artifact`. For new chats the default `inherit` mode uses the initiating chat’s current directory. The `isolated` mode copies this directory and also requires `workspace_create`. A handoff cannot select an arbitrary existing workspace.
- Review other MCP servers and coding tool permissions too. A shell in the shared sandbox can still read and write files. Platform tool grants do not isolate the filesystem.

## Import and export {#import-export}

- **A single agent** exports as a ZIP with `agent.json` and the working directory at its root. Only the saved revision is exported; unsaved changes trigger a prompt first.
- **The installation agent bundle** exports every agent at once. Because it includes environment variables, a confirmation dialog appears before download; share it only with trusted recipients.
- **On import**, name collisions offer overwrite, rename (following the `name_v2` convention), or cancel. Any failure rolls back the entire import.
