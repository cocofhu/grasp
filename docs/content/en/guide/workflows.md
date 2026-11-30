---
title: Build, run, and review a workflow
navTitle: Workflows
description: Connect agent nodes and human gates on the canvas, publish a version, and review its runs.
section: use
order: 20
keywords: [workflow, canvas, node, publish, gate, approval, artifact, run]
---

![Animation: a workflow run moves from request through clarify, spec review, implement and test to delivery, returning to implement on the failure edge.](/assets/help/video/workflow-en.mp4)

## Define delivery steps on the canvas {#canvas}

Open an existing workflow or create one for your team's delivery steps. Use input nodes for requirements and run parameters, agent nodes for roles and objectives, conditions for test outcomes, and output nodes for deliverables.

Add a human gate at a decision that needs review. Decide what reviewers will inspect and what they can approve, then reference upstream inputs or artifacts in node instructions. Workflow variables can be used in supported nodes. Save your changes, validate the canvas, and publish the version you want your team to run.

## Node types {#nodes}

| Node | Purpose |
| --- | --- |
| Input | Where a run starts. Workflow variables marked "Ask" are filled in at start, or passed as `inputs` through the API |
| Agent | Runs an Agent in the sandbox; what it may do comes from its [capabilities](/en/help/agent-studio/#capabilities) |
| Human gate | Pauses the run until someone reviews the artifacts and picks an action, such as approve or send back |
| Branch | Chooses an outlet by condition |
| Set variable | Writes variables for later conditions and prompts |
| Output | Where a run ends, collecting the deliverables |

A run has one active node at a time, and all nodes share one sandbox, so the working directory and uncommitted changes carry through.

## Edges, outlets and conditions {#edges}

There are three kinds of edge: **success** (the default), **failure** and **rollback**. Branch cases, the pass and fail of a verdict artifact, and a gate's actions are **named outlets** on the node. When a node finishes, the chosen outlet goes into `outputs.action` and the engine follows that outlet's edge.

An outlet can have only one success edge without a condition, because the engine follows one edge at a time and never forks.

Edges can carry a `when` condition. An empty condition or `default` always passes; a malformed condition or a missing reference counts as **not met**, so the run never takes a wrong path by accident. Supported forms:

| Form | Example |
| --- | --- |
| Comparison and logic | `==`, `!=`, `<`, `<=`, `>`, `>=`, `&&`, `||`, `+`, `-`, parentheses |
| Variables | `vars.priority == "high"`, or just the variable name |
| Upstream outputs | `nodes.test.outputs.failed > 0` |
| Gate action | `action == "approve"` |
| Artifacts | `exists("spec.md")`, `json("report.json").coverage >= 80` |

## Failure, rollback and retry {#failure}

When a node fails, the error is written to the variable `last_error`, then handled in order:

1. With a **rollback** edge, the run goes back to the target node. Each rollback counts as an attempt, and past the edge's "max attempts" it stops rolling back. If the target is marked as a **checkpoint**, the variable snapshot saved when the run entered it is restored, and the carry variables listed on the edge (such as `last_error`) come along so the next round knows why the last one failed.
2. Without a usable rollback, the **failure** edge is followed.
3. With neither, retryable faults are retried in place up to `engine.node_auto_retry_max` times (default 3).
4. If it still fails, the whole run fails.

## Variables and node limits {#variables}

- Workflow variables are global. Those marked "Ask" are collected at start; the rest are working state changed by set-variable nodes or Agents.
- An Agent node can have a total time limit in minutes. Empty falls back to `sandbox.agent_node_hard_cap_hours`, 24 hours by default.
- If the Agent ends without its required artifacts or plan, the node nudges it again, up to a count you can set from 0 to 10 per node; empty uses the default.
- When a turn has no output or activity for the "Agent inactivity timeout", it is resumed once, and if still idle the turn ends. See [General settings](/en/help/settings/#agent-idle).

## Start a run {#run}

Choose **Run**, enter the request, and check which repositories and branches to clone. The selection, order, and branches are fixed for the run at launch. To add a repository, register and bind it in [Repository settings](/en/help/repositories/). To start runs from CI or other external systems, see [Workflow API](/en/help/api/).

Open run details to inspect each node and its inputs and artifacts. A run can queue while waiting for sandbox capacity. If a node reaches its total time limit, is cancelled, or is taken over, the run shows that reason.

## Review a human gate {#review}

Open the pending item and inspect its conversation, preview, and artifacts. Use the actions available to submit a decision or continue the conversation so the run can advance or return for changes. Check the recipient and expiry before sharing a temporary approval link.

A run remains in the waiting state until someone responds. An eligible E2B sandbox can save and reclaim its resources while the run waits, then resume on response. Docker and Kubernetes environments remain until an explicit stop or cleanup. See [Sandbox lifecycle](/en/help/sandbox-lifecycle/#active-work).

## Verify the outputs {#artifacts}

Once the run finishes, inspect its output node and artifacts. Check that the test report belongs to this run, then verify the final changes and branch. To change how subsequent runs work, edit, save, and publish a new workflow version.
