# Run

## Context

Workflows and execution.

## Responsibilities

`sandboxrecovery.Reader` supplies the workflow environment, MCP token,
repository snapshot, cancellation status and retention policy for a resident.
The session layer uses these records to reconnect the workspace.

Run owns the catalog, visit state, failure summaries and pinned references used by
the browser, engine and MCP. It stores the execution version, session identifier
and dispatch cursor on each run. Launch, delivery and recovery use the persisted
visit and turn identifiers to distinguish retries from new attempts.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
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
None.
<!-- END GENERATED: allowed dependencies -->

## Invariants

Recovery and visit reads preserve the original row filters and ordering.

The Lifecycle Workflow removal unit of work selects session runs in the caller's transaction. It removes their visits and variables, then the associated artifacts and runs. Read-only historical runs survive deletion of the workflow definition.

The Lifecycle Run removal unit of work calls the [Run deletion contract](api/run_deletion.go) to recheck the terminal status and remove the Run-owned rows. It takes the existing Run row lock before WorkspaceChanges cleanup and deletes the Run row last.

The [Artifact file-save contract](api/artifact_file.go) locks the Run row by
its ID before Artifact looks up the name. It reads the workflow ID and name
only when Artifact creates a file record.

The [file delivery flags](api/file_delivery.go) mark the StateRun that
produced the file in the transaction that inserts the delivery receipt.
Startup cancels unfinished legacy runs before dropping obsolete workflow tables.

## In-process state

Run records are written through the existing module transactions.

## Tests

Run `go test ./internal/run/...` from `server/`.
