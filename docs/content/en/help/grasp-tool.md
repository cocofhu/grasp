---
title: Built-in MCP tools in grasp-tool
navTitle: Built-in MCP tools
description: Find the artifact, conversation, preview, and workflow tools provided by grasp-tool in workflows and Solo.
section: use
order: 36
keywords: [MCP, grasp-tool, tool catalog, artifacts, previews, conversation history, node_complete]
---

`grasp-tool` is Grasp's built-in MCP server. Each workflow run and Solo session gets its own endpoint and token. New agents include the preset by default, and Grasp fills in the endpoint and token at runtime. To restore the preset, use **Quick add** on the MCP tab in Agent Studio. [MCP configuration in Agent Studio](/en/help/agent-studio/#mcp)

The tools an agent can use depend on whether it is in a workflow or Solo, its current phase, and its granted capabilities. A `?` marks an optional argument below. The MCP `tools/list` response for the current session provides the full argument schemas.

## Artifacts and file delivery {#artifacts}

| Tool | What it does |
| --- | --- |
| `write_artifact(name, content, kind?)` | Saves a text artifact and returns its `artifact_id`. When omitted, `kind` comes from the file extension. |
| `read_artifact(name)` | Reads an artifact by name when it is accessible in the current run. |
| `list_artifacts()` | Lists the artifacts visible to the agent in the current run. |
| `upload_file_artifact(path, name?)` | Imports a file from the sandbox workspace into artifact storage and returns its ID and revision. |
| `send_file(path, name?, caption?)` | Sends a file from the sandbox workspace as an attachment in the current conversation. |
| `send_artifact(artifact_id, revision?, caption?)` | Sends an existing artifact at a pinned revision. Defaults to the current revision. |

To include test screenshots, upload them with `artifact-upload` in the sandbox and use the resulting artifact names in `set_test_result` under `screenshots[].artifact`.

## Conversation, references, and history {#conversation}

| Tool | What it does |
| --- | --- |
| `ask_question(questions)` | Presents single- or multiple-choice questions in a supported conversation, with optional recommended choices. |
| `ask_form(fields, title?)` | Collects text or URLs when the agent has the form capability. Preflight nodes also call `set_preflight` to save their conclusions. |
| `get_history(view?, cursor?, limit?)` | Reads a summary or paginated message snapshot of the current Solo session. |
| `read_reference(ref, view?, cursor?, limit?)` | Reads conversation snapshots or pinned artifact revisions explicitly referenced by the user. GitHub references return commands for reading the linked content. |
| `list_run_history(all?, only_feedback?, node_id?)` | Lists workflow execution history, focusing on the active phase and human feedback by default. |
| `get_history_detail(node_id, iteration?, include_log?)` | Retrieves details of a specific node execution or gate. |

## Agent credentials {#credentials}

Solo sessions can use these tools. Workflow nodes need the **Use credentials** capability and can access shared credentials. [Agent credentials](/en/help/agent-credentials/#use)

| Tool | What it does |
| --- | --- |
| `list_credentials()` | Lists available credentials with their names, usage notes, and public fields. |
| `use_credential(id)` | Places the credential in the current sandbox and returns the file location and usage instructions. |
| `get_totp(id)` | Returns the current six-digit code and its remaining lifetime for a login credential with TOTP configured. |

## Structured workflow artifacts {#workflow-artifacts}

The agent's capability declaration determines which structured artifacts it can write and which upstream artifacts it can read. With the corresponding tool grant, the agent can call `update_plan_status(id, status)` to update a plan item's progress. [Agent capabilities](/en/help/agent-studio/#capabilities)

| Artifact | Write tool | Read tool |
| --- | --- | --- |
| Clarified requirements `clarified_requirement.json` | `set_clarified_requirement` | `get_clarified_requirement` |
| Preflight checklist `preflight.json` | `set_preflight` | `get_preflight` |
| Research findings `research.json` | `set_research` | `get_research` |
| Root cause `root_cause.json` | `set_root_cause` | `get_root_cause` |
| Two-level plan and design `plan.json` | `set_plan` | `get_plan` |
| Implementation results `implementation_result.json` | `set_implementation_result` | `get_implementation_result` |
| Test report `test_result.json` | `set_test_result` | `get_test_result` |
| Review verdict `review.json` | `set_review` | `get_review` |
| Merge requests `merge_request.json` | `set_merge_request` | `get_merge_request` |

## Previews {#preview}

| Tool | What it does |
| --- | --- |
| `set_preview(port?, url?, label?)` | Registers a preview. Supply exactly one of `port` for a sandbox app or `url` for an external HTTP(S) page. |
| `set_artifact_preview(name)` | Pins a saved artifact to the preview in the current session or workflow conversation. |
| `page_state(session_id)` | Reads visible content and numbered interactive elements in the current preview. |
| `page_click(session_id, index, state_id)` | Clicks the specified element in the preview. |
| `page_input(session_id, index, state_id, text)` | Fills the specified input in the preview. |
| `page_select(session_id, index, state_id, option)` | Selects a dropdown option by its displayed text. |
| `page_scroll(session_id, down?, pages?, index?, state_id?)` | Scrolls the preview or a specified area. Passing `index` requires `state_id`. |
| `live_update(session_id, state, …)` | Reports progress and outcomes for Live variants in supported clarification and review conversations. |

`page_*` tools are available in workflow clarification and review conversations with a direct preview and **Let the agent operate this page** enabled in the chat drawer. Every call uses the `session_id` supplied for the current turn. Actions targeting an element use its number and the latest returned `stateId`, passed as `state_id`. [App preview and Live](/en/help/preview/)

## Completing a workflow node {#node-completion}

After writing the node's required artifacts, the agent calls `node_complete(status, summary?, error?, handoff?, outputs?, checks?)`. Nodes with downstream steps must include `handoff`. In a clarification dialogue, the tool becomes available after the user confirms to continue.

Completed testing or review nodes report `success` and record any failing verdict in the corresponding artifact so the workflow can follow the appropriate branch. Use `failed` when the node cannot complete its work. Grasp runs the platform checks first, followed by any configured business validation.
