---
title: Edit agents in Agent Studio
navTitle: Agent Studio
description: Manage instructions, skills, MCP, environment variables, tool permissions, model groups and configuration versions.
section: use
order: 35
keywords: [Agent Studio, agents, AGENTS.md, skill, skills, MCP, mcp.json, environment variables, capabilities, import, export, ZIP, team]
---

Open Settings → Agent Studio and select the name at the top left to switch agents. Each agent has its own instructions, skills, MCP servers, environment variables, tool permissions and model groups. See [Model groups and agents](/en/help/agents-models/).

## How changes are saved {#saving}

- **Automatic saving** applies when you choose or reset an icon, change tool permissions, or change the default model group or available groups. Confirming an action on an MCP card saves the current MCP list. Your drafts on other tabs stay open.
- **Manual saving** applies to instructions, skill files, environment variables and raw JSON. Select **Save** at the top right or press Ctrl+S or ⌘S to save all drafts. A dot marks each tab with unsaved changes. If JSON is invalid, the editor keeps your input across tabs so you can fix it before saving.
- Changes you type after pressing **Save** stay in your draft, even if an earlier automatic save is still running. When you switch agents or leave the editor with unsaved changes, you can save, discard or cancel.
- After a temporary failure, **Retry** saves only the affected settings. If another page changed or deleted this agent, Studio stops the save and keeps your input. Copy your edits before refreshing to check the latest configuration.

## Create an agent or a team {#create}

- **New agent** lets you configure a role, models, services and tool grants.

## Instructions and skills {#files}

Each chat has its own tool configuration directory in the sandbox. Studio manages agent configuration files. Project files stay in the workspace selected for the chat. Typical configuration files include the following.

- `AGENTS.md` at the root of the configuration directory describes the role, constraints, and delivery standards.
- Store each skill in `skills/<name>/SKILL.md` and invoke it with `/skill <name>`. See [Chat commands](/en/guide/conversations/#commands).
- Open a skill card to create, edit or import templates, scripts and reference material.

Studio saves the instructions you enter verbatim in `AGENTS.md`. You can leave the field blank and fill it in later under **Instructions**. You can switch coding tools without copying these instructions.

Use **Instructions** to edit and preview the current agent’s instructions, then choose **Save**.

### Create a skill {#new-skill}

1. Open the agent’s **Skills** tab and choose **New skill**. If you already have skills, the button is at the top right.
2. Enter a folder name such as `code-review`. The folder name determines the command `/skill code-review`. Avoid spaces and slashes.
3. Press Enter or choose **Create and edit** to open `skills/code-review/SKILL.md`. In **Skill details**, replace the suggested description with a short explanation of when to use the skill. Codex needs a nonempty description to discover it. Then write instructions in the Markdown body. Choose **Edit source** to edit the entire file including the YAML header.
4. To add a file, select **+** above the file tree, choose **New file** and enter a relative path such as `scripts/check.py`. You can also use **Quick add** to pick a folder for scripts, references or assets before entering the filename. **Import text file** accepts one UTF-8 text file up to 512 KiB.
5. Choose **Save** in the top right to save all changes together.

To import an existing skill, select **Upload folder** in the **Skills** list or drop the folder onto the list. Choose the folder that directly contains `SKILL.md`, such as `code-review/`. Importing a single skill opens it in the editor.

### Manage skill files {#skill-files}

The count on a card includes the entry file and files in subfolders. On desktop, select files in the left panel. On mobile, tap the filename above the editor to switch files. Use `/` in the path to create nested folders. Folders persist with their files and disappear when you move or delete their last file.

Select **+** above the file tree, then choose **Upload files** to select one or more files or **Upload folder** to import a directory. Drop items onto a highlighted folder to add them there. The editor and empty space in the file tree target the skill root. Uploading `assets/` preserves paths such as `assets/samples/request.json`.

Use UTF-8 text files up to 512 KiB each, with a total of up to 4,096 files and 64 MiB per Agent, including existing files and instructions. Other settings can use up to 2 MiB. A conflict, invalid path or unreadable file cancels the batch and leaves existing files intact. **Back to skills** at the bottom keeps your draft. Choose **Save** at the top right to apply the changes.

Add `[Checklist](references/checklist.md)` in `SKILL.md` to open that file from the preview. Update links when you move or rename a file. You can edit the entry file. The skill editor keeps its name and prevents individual deletion. **Delete skill** removes the entire folder when you save.

Select a skill card to edit its files. Select the `/skill` command at the bottom of the card to copy it. The agent ZIP includes the skill folders and their contents.

Switching tabs keeps your draft. Choose **Save** to apply changes the next time the configuration loads. Saving preserves existing custom files. To edit other files outside skill folders, export the agent, edit its files and import it again. Grasp copies custom `rules/` files unchanged. Each coding tool decides whether to load them.

### View and restore versions {#history}

On desktop, select **Version history** at the top of the agent editor. Browse all revisions or filter them by filename. Select a revision to view its full diff.

Save or discard pending changes before restoring. Even with a file filter, restoring a revision replaces **all configuration files** and removes files created afterwards. A restore entry is added to the existing history.

## MCP {#mcp}

The **MCP** tab lists the current agent’s servers. Adding, editing or removing a server affects only this agent.

- Select **Add MCP server**, then choose a preset under **Quick add** to add and save it. Configured presets show **Added**. Cards indicate when a preset requires the desktop image.
- Select **Custom** to enter a connection manually. Switching tabs keeps your input. If no presets are available to add, the dialog opens on **Custom**.
- To import a single server, paste its `mcpServers` JSON into **Server name** on an empty form. Review the fields, then select **Add and save**. Existing servers stay in the list. Header and environment values are hidden by default.
- Select a card to edit it. For HTTP, enter a URL and headers. For stdio, enter a command, arguments and environment variables. Switching transports keeps both sets of inputs in the dialog. Saving submits only the selected transport.
- Enter one command argument per line. For imported arguments containing empty strings, surrounding spaces or line breaks, the editor shows a JSON array of strings. Each element represents one complete argument.
- Choose **Add and save**, **Save changes** or confirm removal to save the current MCP list. Changes on other tabs stay in your draft. If saving fails, the dialog keeps your input so you can retry.
- Cards show a summary such as the host or executable name. **Raw JSON** shows the full list and may reveal sensitive values. After editing JSON, select **Save** at the top right. If you return to the cards first, saving a server also saves your edits to the list.

Most tools use `mcp.json`. OpenCode and Codex use `opencode.json` and `config.toml` respectively.

For the tools `grasp-tool` provides and when they are available, see the [built-in MCP tool catalog](/en/help/grasp-tool/).

## Environment variables {#env}

When you create an agent in Studio, **Confirm → Shared caches** enables Go builds (`GOCACHE`), Go modules (`GOMODCACHE`), pip (`PIP_CACHE_DIR`), uv (`UV_CACHE_DIR`) and pnpm 12 (`PNPM_CONFIG_STORE_DIR`) by default. Chats in the same project sandbox can read and write these directories. Share caches only between trusted chats.

Turn off an option to leave its variable out of the new agent. You can also edit or remove the variable later on the **Env vars** tab and select **Save**. Removing a variable leaves cached files in place and lets the platform or tool choose the path. Existing agents keep their settings.

Keep only ordinary values in the agent environment. Manage API keys, Git tokens and SSH keys in Settings → Credentials or Settings → Repositories.

## Grant platform tools {#capabilities}

After adding `grasp-tool`, select only the tools the agent needs. An empty grant list gives no platform tools.

- An artifact reviewer might use `list_artifacts` and `get_artifact`. Granting `send_artifact` also lets the assistant attach a workspace file or a specific saved revision to this conversation.
- Grant the [side chat tools](/en/help/grasp-tool/#handoff) separately. A main chat can create and list side chats, send messages and poll for results. Side chats can only discover themselves and their parent and read the parent’s messages.
- Review other MCP servers and coding tool permissions too. A shell in the shared sandbox can still read and write files. Platform tool grants do not isolate the filesystem.

## Import and export {#import-export}

- **A single agent** exports as a ZIP containing `agent.json` and the configuration files. Only the saved revision is exported. Unsaved changes trigger a prompt first.
- **The installation agent bundle** exports every agent at once. Because it includes environment variables, a confirmation dialog appears before download; share it only with trusted recipients.
- **On import**, name collisions offer overwrite, rename (following the `name_v2` convention), or cancel. Any failure rolls back the entire import.
