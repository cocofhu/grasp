---
title: Trigger workflows by API
navTitle: Workflow API
description: Create API keys for a published workflow, then start runs, check status, download artifacts, and cancel runs from external systems.
section: use
order: 25
keywords: [API, /v1, API key, Bearer, CI, external trigger, run_id, waiting_human, artifact download, cancel]
---

![Animation: create a key under API access, start a run with curl and get a run_id, poll the status through queued, running, waiting_human, and completed while a gate is approved in Grasp, then list and download artifacts.](/assets/help/video/api-en.mp4)

External systems such as CI pipelines, ticketing tools, and internal portals can start workflows through the standalone `/v1` API. It authenticates separately from the browser `/api` endpoints and triggers **published** versions only.

## Create an API key {#keys}

1. Publish the workflow, then open API access in the workflow editor.
2. Select Create key and enter a descriptive name (for example `ci-pipeline`).
3. Copy the full key immediately. Plaintext is displayed once; afterwards the list shows only the prefix and last four characters.

Each key is scoped to a single workflow. A workflow can hold multiple named keys that can be revoked individually. Only key hashes are stored; keep keys in your external system's secret store rather than front-end code or public repositories. The API access page also lists the workflow's expected `inputs` keys derived from its input node.

## Endpoints {#endpoints}

Include `Authorization: Bearer <API_KEY>` with every request. Authentication failures return `401`; a workflow ID that does not match the key, or a resource belonging to another workflow, returns `404`.

| Method and path | Purpose |
| --- | --- |
| `POST /v1/workflows/{id}/runs` | Start a run; returns `run_id` and initial `status` |
| `GET /v1/runs/{id}` | Fetch run status |
| `GET /v1/runs/{id}/artifacts` | List artifacts produced by the run |
| `GET /v1/artifacts/{id}/download` | Download an artifact file |
| `POST /v1/runs/{id}/cancel` | Cancel the run |

All fields in the start payload are optional:

| Field | Meaning |
| --- | --- |
| `inputs` | Input variables; valid keys are listed on the API access page |
| `trigger` | `api` (default) or `manual` |
| `tags` | Run tags |
| `env` | Environment variables injected into this run's sandbox, formatted as `[{"key": "…", "value": "…", "secret": true}]`; secret values are masked on read |

```bash
export GRASP=https://grasp.example.com
curl -X POST "$GRASP/v1/workflows/wf_9f2/runs" \
  -H "Authorization: Bearer $GRASP_KEY" -H "Content-Type: application/json" \
  -d '{"inputs": {"requirement": "Add dark mode to settings"}}'
# {"run_id":"run_42","status":"queued"}

curl -H "Authorization: Bearer $GRASP_KEY" "$GRASP/v1/runs/run_42"
# {"run_id":"run_42","status":"waiting_human","current_node":"sign-off", …}

curl -H "Authorization: Bearer $GRASP_KEY" "$GRASP/v1/runs/run_42/artifacts"
# [{"artifact_id":"a_17","name":"spec.md","kind":"…","size_bytes":12700}]

curl -OJ -H "Authorization: Bearer $GRASP_KEY" "$GRASP/v1/artifacts/a_17/download"
```

## Run status {#status}

| Status | Meaning |
| --- | --- |
| `queued` | Waiting to start, for example for sandbox capacity |
| `running` | Actively executing; `current_node` identifies the active node |
| `waiting_human` | Paused at a human gate or clarification node awaiting action in Grasp |
| `completed` | Completed |
| `failed` | Failed; `error` explains the cause |
| `cancelled` | Cancelled |

Poll the run status until completion. When a run enters `waiting_human`, continue polling or notify an approver to resolve it in Grasp's inbox.

## Current limitations {#limits}

Webhook callbacks, SSE or WebSocket event streams, external approval completion, OpenAPI export, and cross-workflow platform keys are not yet supported. Runs triggered via `/v1` are recorded in the audit log with the user API key as caller.
