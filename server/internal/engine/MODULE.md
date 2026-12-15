# Workflow engine

## Context

Workflows and execution.

## Responsibilities

Admit runs, advance input, Agent and output nodes, and recover work from durable run and turn records. Follow success edges and bounded rollbacks.

The session executor decides the next action from the persisted receipt, judgement and remaining budgets before mutating the visit. Withdrawing an undelivered confirmation revokes that authorization. A new confirmation requires another user action.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

HTTP uses the engine for workflow launch, replies, cancellation and retries. The engine defines the session port in `api`. The server binds it to Solo sessions.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `agentcatalog`
- `audit`
- `chatsession`
- `mcp`
- `modelconfig`
- `nodereg`
- `project`
- `run`
- `runtime`
- `tokenledger`
- `workflow`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Run owns the cursor and visit records. ChatSession owns the durable receipts. The engine records a stable request ID before submitting a turn and checks the run, visit and turn of a terminal receipt before advancing. Only artifacts from the current visit count toward required products. Once a required product establishes a failing verdict, the visit takes the failure route even if a different product is missing. A request for missing products must never overwrite that verdict.

A failed artifact read leaves the receipt pending for another read of the same revision. An automatic visit accepts supplemental messages while its controlling turn is active. Only that turn may complete the visit. A newer supplemental review can veto delivery. It cannot replace a primary failure or provide a missing primary output. A failed plan lookup leaves the receipt pending for another read. A user stop without a committed verdict leaves the automatic visit failed until an explicit retry.

Confirmation requests carry the visit the user saw and a client UUID. Replaying that UUID within the visit cannot authorize another turn. A subsequent clarification starts with a generated opening containing the new task and handoff in its private instruction.

The Reply unit of work checks the controlling receipt and records a supplemental request in the same transaction. A terminal automatic turn contributes its execution interval once, even while its verdict waits for earlier accepted inputs. Recovery validates the same rollback destinations and outlet uniqueness as launch.

## In-process state

Workers, capacity signals and progress subscriptions are transient. On restart the scheduler resumes admission and reconciles pending work from the database. Only the session adapter handles the resident sandbox.

## Tests

Run `go test ./internal/engine/...` from `server/`.
