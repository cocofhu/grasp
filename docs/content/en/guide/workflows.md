---
title: Build and run a workflow
navTitle: Workflows
description: Connect agents on the canvas, clarify the task in a run session, and check the results after each review.
section: use
order: 20
keywords: [workflow, canvas, node, publish, rollback, artifact, run, Solo]
---

## Define delivery steps on the canvas {#canvas}

Open or create a workflow. Connect an input, agents and an output. Save the draft and publish it for the home page and API. Each run keeps the graph it started with. Later edits apply to future runs.

The default workflow takes a clarified requirement through implementation and test review. A failed review can send the work back to implementation.

## Node types {#nodes}

| Node | Purpose |
| --- | --- |
| Input | Collect the request and run parameters. |
| Agent | Carry out a task, write the required artifacts and report the result according to the agent's [capabilities](/en/help/agent-studio/#capabilities). |
| Output | End the run and collect the results. |

## Success and rollback edges {#edges}

A success edge leads to the next step. A rollback edge leads to an earlier step that needs another attempt. The agent declares required outputs and verdict artifacts in `capabilities.writes`. The canvas uses these declarations directly.

If an older graph contains an assignment, branch, human gate, failure edge or `when` condition, follow the prompt to edit it. Validation runs on save, publish and launch. Publish the corrected version for external callers. Public approval and preview sharing links have expired.

## Failure, rollback, and retry {#failure}

In the default workflow, a failed test or review triggers rollback even when another required file is missing. The workflow requests missing files only if no result has established a failure. When `test_review` reports a failed verdict, `implement` fixes the issue in the same workspace. The next review must produce fresh artifacts. Each rollback edge allows three rollbacks by default. Exhausting the limit fails the run and notifies the initiator. Select a visit in run details to inspect its results and failure reason.

## Variables and environment {#variables}

Supply variables marked for prompting at launch. The first dialogue on the success path receives the opening message. If that path has no dialogue, leave the message blank and use variables to pass requirements. Each run has one conversation and reuses its sandbox across nodes. Progress lives in the database so the conversation can resume after an idle pause or sandbox reclamation.

## Start a run {#run}

Launch from the editor, select a workflow and send a message on the home page, or use the [workflow API](/en/help/api/). Check the selected repositories and branches. Runs queue while sandbox capacity is full. The canvas tracks progress. The conversation uses the same tools as [Solo](/en/guide/solo/).

## Reply and continue {#review}

Answer questions, complete forms, attach images or use `@` to reference context. In a signed-in preview, pick an element to annotate. Queue a message or interrupt when supported. Choose the confirmation action once the requirements are clear. The default clarification agent produces `clarified_requirement` and `plan` before implementation begins.

The initiator and administrators can control the session. Other members can view it. Grasp records administrator actions in the audit log. A `/v1` status of `waiting_human` means the conversation is waiting for your reply.

## Verify the outputs {#artifacts}

Check the artifacts in the conversation drawer, run details or `GET /v1/runs/{id}/artifacts`. Inspect the latest test review and delivery link. Runs created by the retired engine remain available as read-only history. The upgrade cancels unfinished legacy runs. To continue, launch a new run with a compatible graph.
