---
title: Build, run, and review a workflow
navTitle: Workflows
description: Connect agent nodes and human gates on the canvas, publish a version, and review runs and artifacts.
section: use
order: 20
keywords: [workflow, canvas, node, publish, gate, approval, artifact, run]
---

![Animation: a workflow run moves from request through clarify, spec review, implement and test to delivery, returning to implement on the failure edge.](/assets/help/video/workflow-en.mp4)

## Define delivery steps on the canvas {#canvas}

Open an existing workflow or create one matching your team's delivery stages: use input nodes to declare requirements and launch parameters, agent nodes to configure roles and objectives, branch nodes to route test verdicts, and output nodes to collect final deliverables.

Insert a human gate wherever human sign-off is required. Define what reviewers inspect and which actions they can take, then reference upstream inputs or artifacts inside node instructions. Workflow-level variables are accessible across supported nodes. Save, validate the canvas, and publish a version before running it with your team.

## Node types {#nodes}

| Node | Purpose |
| --- | --- |
| Input | Entry point of a run. Workflow variables marked **Ask** are filled in at launch or supplied under `inputs` via the API |
| Agent | Runs an agent inside the sandbox; permitted actions come from its [capabilities](/en/help/agent-studio/#capabilities) |
| Human gate | Pauses execution until a reviewer inspects artifacts and submits an action such as approve or send back |
| Branch | Routes execution to an outlet based on conditional expressions |
| Set variable | Writes or updates variables used by downstream conditions and prompts |
| Output | Exit point of a run, collecting final deliverables |

A run executes one active node at a time, and all nodes share one sandbox so the working directory and uncommitted edits carry forward across stages.

## Edges, outlets, and conditions {#edges}

Edges come in three types: **success** (default), **failure**, and **rollback**. Branch cases, pass/fail verdicts from structured artifacts, and human gate actions are **named outlets** on a node. When a node finishes, the selected outlet is written to `outputs.action`, and the engine follows the matching edge.

Each outlet allows at most one unconditional `success` edge; the engine follows a single path per transition and never forks implicitly.

Edges accept optional `when` expressions. An empty condition or `default` always evaluates to true, whereas malformed syntax or missing references evaluate to **false** to prevent unintended routing. Supported forms:

| Form | Example |
| --- | --- |
| Comparison and logic | `==`, `!=`, `<`, `<=`, `>`, `>=`, `&&`, `\|\|`, `+`, `-`, parentheses |
| Variables | `vars.priority == "high"`, or the bare variable name |
| Upstream outputs | `nodes.test.outputs.failed > 0` |
| Gate action | `action == "approve"` |
| Artifacts | `exists("spec.md")`, `json("report.json").coverage >= 80` |

## Failure, rollback, and retry {#failure}

When a node fails, the error message is stored in `last_error` and handled in this order:

1. If a **rollback** edge exists, execution returns to the target node. Each rollback counts against the edge's maximum attempts limit. If the target node is marked as a **checkpoint**, Grasp restores the variable snapshot saved upon entry and carries forward any listed variables (such as `last_error`) so the next pass has failure context.
2. Without an eligible rollback edge, the engine follows the **failure** edge.
3. With neither edge configured, retryable faults retry in place up to `engine.node_auto_retry_max` times (default `3`).
4. If the fault persists, the run fails.

## Variables and node limits {#variables}

- Workflow variables are global to the run: variables marked **Ask** are collected at launch, while remaining variables act as mutable state updated by set-variable nodes or agents.
- Agent nodes accept a per-node time limit in minutes. Leaving it empty falls back to `sandbox.agent_node_hard_cap_hours` (`24` hours by default).
- If an agent finishes without submitting required artifacts or a plan, the node issues follow-up prompts up to a configurable limit (`0`–`10`, or the default when empty).
- When a turn produces no output or process activity for the configured **Agent inactivity timeout**, Grasp attempts one recovery before ending the turn. See [General settings](/en/help/settings/#agent-idle).

## Start a run {#run}

Click **Run**, enter the request, and confirm which repositories and branches to clone. Repository selection, order, and branches are locked at launch; add new repositories under [Repositories and Git access](/en/help/repositories/). To trigger runs from CI or external tooling, see [Workflow API](/en/help/api/).

Run details display live node status, inputs, and artifacts. Runs queue when sandbox capacity is full; reaching a time limit, manual cancellation, or takeover records the corresponding reason in run details.

## Review a human gate {#review}

Open the pending item in the inbox to review the agent conversation, app preview, and artifacts, then submit a decision or continue the conversation to advance or return the step. Verify recipients and expiry before sharing a temporary approval link.

Runs stay suspended while waiting for human input. An eligible E2B sandbox can save and release compute resources during the wait and resume automatically once a decision arrives, whereas Docker and Kubernetes environments stay running until explicitly stopped or cleaned up. See [Sandbox lifecycle](/en/help/sandbox-lifecycle/#active-work).

## Verify the outputs {#artifacts}

After completion, inspect the output node and artifact library to confirm that test reports belong to this run and verify the final diffs and target branch. To adjust the flow for future runs, edit the canvas, save, and publish a new version.
