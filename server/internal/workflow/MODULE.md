# Workflow

## Context

Workflows and execution.

## Responsibilities

Workflow manages workflow edit heads, versions, publication status, repository bindings, and Home visibility.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `WorkflowDef`
- `WorkflowVersion`
<!-- END GENERATED: owned tables -->

`internal/store` owns WorkflowDef and WorkflowVersion. `schema` registers them in the original second and third positions.

## Public API

- `api` provides workflow values and HTTP catalog contracts. Engine reads the edit head or published version at launch, preserves its read errors, and then freezes the Run graph and repositories.
- `workflowgraph/models` is shared by edit heads, versions, Run snapshots, Workspace variables, and portable imports. Decoding an import still reports the original type names.
- `keyowner` and `workspaceview` provide the existing read ports for Identity validation and Workspace queries.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `agentcatalog`
- `project`
- `workspace`
<!-- END GENERATED: allowed dependencies -->

## Invariants

- `internal/app` preserves validation and versioning. A content change appends a version. A settings-only change follows the original save path. Publishing again and restoring equivalent content preserve existing state. Project validates repository existence. The original validators and readers supply node types and Agent definitions.
- `internal/store` preserves statement order and transactions for saving, publishing, pruning, and renaming Agents. Pruning checks Run references with its original query.
- In the Lifecycle Workflow removal unit of work, Run and Artifact clean up their records before Workflow calls `DeleteVersionsAndHead` in the same transaction.
- In the Lifecycle Project removal unit of work, Workflow clears default repositories. In Engine's Run start unit of work, Workflow writes the last run time in the caller's transaction after Run saves the run and its variables.

## In-process state

Edit and publication state lives in the workflow rows. The shared graph types describe both edited and frozen values.

## Tests

Integration tests use `workflowtest` and the real schema. Run `go test ./internal/workflow/...` from `server/`.
