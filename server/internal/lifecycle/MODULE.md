# Lifecycle

## Context

Workflows and execution. Application orchestration.

## Responsibilities

Lifecycle coordinates deletions and cleanup across domains. The manifest registers its units of work in `server/architecture.json`.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

- `CredentialRemoval.RemoveCredential` first has Credential read and validate the credential. For a `model_api` credential, Modelconfig removes its model connections before Credential deletes the credential.
- `ProjectRemoval.RemoveProject` first has Workflow remove the repository from its defaults, then has Project delete the repository.
- `RunRemoval.RemoveRun` rechecks terminal status, deletes node state, variables, current artifacts, gates, conversations, references, preview records, and sandbox records, then retires workspace archives and deletes the Run. All owners participate in the same transaction.
- `WorkflowRemoval.RemoveWorkflow` finds the Run IDs, then removes node state, variables, current artifact rows, gates, conversations, and Runs in that order. It deletes Workflow versions and the workflow head last. If there are no Runs, it performs the lookup and the final two deletions.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `artifact`
- `credential`
- `modelconfig`
- `preview`
- `project`
- `run`
- `sandbox`
- `workflow`
- `workspacechanges`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Each unit of work gives all participating owners the same database transaction from its context. Credential callers run the Codex cleanup after commit.

## In-process state

The unit of work borrows the caller's database connection and passes the transaction through the request context.

## Tests

Run `go test ./internal/lifecycle/...` from `server/`. The work unit tests exercise ordering, rollback, and cross-domain effects.
