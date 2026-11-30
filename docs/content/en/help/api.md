---
title: Trigger workflows by API
navTitle: Workflow API
description: Create API keys for a published workflow, then start runs, check status, download artifacts, and cancel runs from external systems.
section: use
order: 25
keywords: [API, /v1, API key, Bearer, CI, external trigger, run_id, waiting_human, artifact download, cancel]
---

![Animation: create a key under API access, start a run with curl and get a run_id, poll the status through queued, running, waiting_human, and completed while a gate is approved in Grasp, then list and download artifacts.](/assets/help/video/api-en.mp4)

External systems such as CI, ticketing, or internal platforms can start workflows through the separate `/v1` API. It is authenticated separately from the browser's `/api` and only triggers **published** versions.

## Create an API key {#keys}

1. Publish the workflow and open API access in the workflow editor.
2. Choose Create key and give it a name that shows its purpose, such as `ci-pipeline`.
3. Copy the full key. It is shown only this once; afterwards the list shows only a prefix and the last four characters.

Each key works for that one workflow only. A workflow can have several named keys, revoked individually. Only hashes are stored; keep the key in the external system's secret store, never in front-end code or public repositories. The API access page also lists the workflow's `inputs` fields, taken from the variables its input node asks for.

## Endpoints {#endpoints}

Send `Authorization: Bearer <API_KEY>` with every request. Authentication failures return 401; a workflow ID that does not match the key, or a resource from another workflow, returns 404.

| Method and path | Purpose |
| --- | --- |
| `POST /v1/workflows/{id}/runs` | Start a run; returns `run_id` and the initial `status` |
| `GET /v1/runs/{id}` | Get the status |
| `GET /v1/runs/{id}/artifacts` | List the run's artifacts |
| `GET /v1/artifacts/{id}/download` | Download an artifact file |
| `POST /v1/runs/{id}/cancel` | Cancel the run |

Every field of the start request is optional:

| Field | Meaning |
| --- | --- |
| `inputs` | Input variables; names are listed on the API access page |
| `trigger` | `api` (default) or `manual` |
| `tags` | Run tags |
| `env` | Environment injected into this run's sandbox, as `[{"key": "…", "value": "…", "secret": true}]`; secret values are masked when queried |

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
| `running` | Running; `current_node` is the active node |
| `waiting_human` | Stopped at a human gate or clarification; someone must act in Grasp |
| `completed` | Finished |
| `failed` | Failed; `error` gives the reason |
| `cancelled` | Cancelled |

Poll the status; on `waiting_human`, keep waiting or tell the owner to handle it from Grasp's inbox.

## Not supported yet {#limits}

Webhook callbacks, SSE or WebSocket events, completing human approvals externally, OpenAPI export, and platform-wide keys across workflows. Runs started through the API appear in the audit log with the user API key as the caller.
