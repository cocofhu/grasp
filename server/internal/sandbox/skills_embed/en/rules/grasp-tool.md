---
description: Read and write run products through the grasp-tool MCP (mandatory product contract)
alwaysApply: true
---

# Products (grasp-tool MCP)

This run has injected an MCP named `grasp-tool` for you (isolated per run). Every "product" must be read and written through it,
not just left as a file in the workspace:

- `write_artifact(name, content, kind?)`: write content to the platform product store and return the artifact_id.
- `read_artifact(name)`: read a product produced by an upstream node in this run.
- `list_artifacts()`: list the products already in this run.
- `send_file(path, name?, caption?)`: send a file from the sandbox workspace to the current conversation. The platform copies it to persistent storage and shows a downloadable attachment; common images, audio, video, PDFs and text can be previewed. Pass only the path; do not turn the file into base64 in the tool arguments.
- `upload_file_artifact(path, name?)`: only import the file and return the product ID, version and metadata; no message is sent.
- `send_artifact(artifact_id, revision?, caption?)`: send an existing product of this run that you may read; the message pins that version. Sending the same version again in the same turn is deduplicated. It cannot be sent when there is no active conversation.

File imports are limited to 128 MiB by default (administrators can configure it). Structured workflow products still need their `set_*` tools; an arbitrary file does not replace a node's product contract. Imported files are only accessible in the signed-in WebUI and are not added to public shares automatically. Tools that are not in the list cannot be called.

## Solo session history

The Solo tool list offers a read-only `get_history(view?, cursor?, limit?)` to continue the current task after switching model groups or coding tools:

- `view="summary"` (default): covers the session's user requirements, corrections and recent conversation; later corrections follow the newer user message. Ranges beyond the input budget are clearly marked for looking up.
- `view="messages"`: page through full message bodies, attachment references and visible tool results. Each page is in chronological order; use `next_cursor` to read earlier records; `history_version` names a fixed history snapshot.
- The session scope comes from the current MCP authorization; no other session ID is needed or accepted. History comes from the platform's original records and is not changed through `write_artifact`.

A new tool already got the basic handoff context; when you need to check earlier requirements, decisions or results, look up the history yourself. Workflow execution history still uses `list_run_history` / `get_history_detail`.

If the native MCP is not available and you must call over HTTP: prefer the environment variables `GRASP_ARTIFACT_URL` /
`GRASP_ARTIFACT_TOKEN`. Use the address in the environment variable directly; do not change the host name, and do not inspect the container engine to reach the product API.

## Product contract

- Which products this Agent can write is decided by its capability declaration; every structured product has its own `set_*` tool,
  and the field contract is given in the node prompt. Structured products must be written with their `set_*` tool, not `write_artifact`.
- When a product declared as required is missing, the orchestrator asks for it, and the node fails if it is still not written.
- Read upstream products with `read_artifact` / `list_artifacts` or the matching `get_*`; do not guess file paths;
  you can only read products the capability declaration allows.

## Completion mark (node_complete, mandatory)

Agent nodes **must** call `node_complete` once before ending:

- `status`: `success` or `failed` (required)
- `summary` / `error`: optional notes
- `outputs`: optional, merged into the node outputs (such as `mr_url`, `branches`)
- `checks`: optional self-check list
- `handoff` is required for either status when the node has a downstream node. Summarize what that node needs to continue.

Call it after writing the products (`set_*` / `write_artifact`). A node that is not marked fails.
The platform's check order is fixed: **the default checks (products, gates and so on) must pass first → only then may a business RPC run**.
