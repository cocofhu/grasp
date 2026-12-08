# Workflow engine

## Context

Workflows and execution.

## Responsibilities

Execute workflow nodes, coordinate gates and human conversations, and restore active runs.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

The engine takes the existing workflow, Run, provider, and tool contracts. HTTP uses it for workflow launch and interaction.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `agentcatalog`
- `artifact`
- `audit`
- `chatcmd`
- `chatsession`
- `mcp`
- `modelconfig`
- `nodereg`
- `pagebridge`
- `preview`
- `project`
- `run`
- `runtime`
- `share`
- `solo`
- `tokenledger`
- `visitmodel`
- `workflow`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Run owns persisted visits and turn records. The engine freezes launch inputs before execution and uses the same state transitions when reattaching.

## In-process state

The process owns workflow execution, admission, and live review state. Persistent process recovery uses the Run and Sandbox records.

## Tests

Run `go test ./internal/engine/...` from `server/`.
