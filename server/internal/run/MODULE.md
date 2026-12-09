# Run

## Context

Workflows and execution.

## Responsibilities

`SandboxRecovery` contracts in `api` describe the frozen node, repositories
and visit used to resume a workflow sandbox. `sandboxrecovery.Reader` owns
the Run, variable and visit reads and keeps their original predicates and
order. The reader uses the original database connection, and an absent
visit leaves the provider's default route in place.

Test the Sandbox caller with
`go test ./internal/sandboxops/resident -run '^TestWorkflowColdRecovery'`.

`VisitSelectionStore` reads an individual node visit in the original
iteration and latest-row order. The caller supplies the model choice after
validation, and the store writes the original selection fields on the same
conversation row. The `visitmodel` application owns the selection rules.

Run manages the catalog, visit state, failure summaries and references used by
the browser, engine and MCP. The same database connection serves listing,
activity ordering, latest-visit selection, pending Gate lookup and existing
deletion. Inbox composes the result of those reads with conversation and Share
status. Handlers use a separate VisitModels dependency for next-turn model
selection.

The store owns pinned Run references. Its schema registration keeps the
original twelfth slot. History checks Run ownership before asking Run for the
pinned reference. Variables are projected to Run's API shape when returned
over HTTP. Cross-module deletions and startup operations keep the current
transaction boundaries and order for #1474.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `Gate`
- `ReactConversation`
- `Run`
- `RunReference`
- `RunVariable`
- `StateRun`
<!-- END GENERATED: owned tables -->

## Public API

`SandboxAgentLanguage` reads the frozen Run graph with the original `id` and `graph` projection. It returns the node language or the agreed language for a shared sandbox.

The catalog and visit projections are exposed through the module and `api`.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `workflow`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Recovery and visit reads preserve the original row filters and ordering.

The Lifecycle Workflow removal unit of work uses the caller's transaction when Run looks up IDs and deletes its state, variables, gates, conversations, and records. Artifact removal runs between the variable and gate deletes.

The Lifecycle Run removal unit of work calls the [Run deletion contract](api/run_deletion.go) to recheck the terminal status and remove the Run-owned rows. It takes the existing Run row lock before WorkspaceChanges cleanup and deletes the Run row last.

The [Artifact file-save contract](api/artifact_file.go) locks the Run row by
its ID before Artifact looks up the name. It reads the workflow ID and name
only when Artifact creates a file record.

The [file delivery flags](api/file_delivery.go) mark the optional StateRun
row before marking the conversation for its Run, node, and iteration. Both
writes use the transaction that inserts the delivery receipt.

## In-process state

Run records are written through the existing module transactions.

## Tests

Run `go test ./internal/run/...` from `server/`.
