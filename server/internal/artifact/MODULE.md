# Artifact

## Context

Artifacts, previews, and tools.

## Responsibilities

Store current content and revisions for Run and Solo artifacts, open files within the authorized scope, and deliver a selected revision to the originating turn.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `Artifact`
- `ArtifactDelivery`
- `ArtifactVersion`
<!-- END GENERATED: owned tables -->

See the [module manifest](../../modules/artifact.json). This phase uses the existing table definitions and initialization registry. [Table registration pause](https://github.com/cocofhu/grasp/issues/1469#issuecomment-7469411126)

## Public API

[Service contract](api/service.go), [DTOs](api/types.go), [delivery queries](api/delivery_query.go), and [reference queries](api/references.go). `New` wires the database implementation. `API()` provides the service contract. MCP assembles its adapters from the public contracts. Artifact REST handlers and shared file responses live in [httpapi](httpapi/).

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
None.
<!-- END GENERATED: allowed dependencies -->

See the [module manifest](../../modules/artifact.json) for the dependencies. [Artifact names](api/names.go) defines the filename and kind rules used by storage and MCP. File saves and delivery use their existing transaction boundaries. [Cross-module transactions #1474](https://github.com/cocofhu/grasp/issues/1474)

## Invariants

The Lifecycle Workflow removal unit of work calls `DeleteWorkflowArtifacts` to remove the current artifact rows by Run ID in the same transaction. Existing versions and delivery records are retained.

The Lifecycle Run removal unit of work uses the [Run deletion contract](api/run_deletion.go) to delete current artifact records for that Run. Existing revisions and delivery records remain available to their owning storage.

Workflow checks use `LookupContent` to distinguish a missing optional input from a failed read.

Artifacts with the same name in one run retain their original ID and advance their revision. File saving writes the payload before committing its reference. Delivery pins the artifact revision and originating turn. Repeated delivery returns the existing record.

The [file-save unit of work](../sandboxops/artifact_file.go) calls the
[Artifact revision writer](api/file_save.go) after locking the namespace.
Artifact locks the named row, updates its file flags or records the prior
revision, and saves the current row. A new file reads its Run attribution from
inside the transaction.

The [file delivery contract](api/delivery_write.go) inserts the prepared
receipt before Run or Solo persists its side of the delivery. A repeated
delivery reads the committed receipt. Artifact publishes a first delivery
after its transaction commits.

## In-process state

Each service instance holds the file size limit supplied by the composition root. Artifact records, revisions, and deliveries persist in the database and file store.

## Tests

Run `go test ./internal/artifact/...` from `server/`. `artifacttest` runs the same contract against the in-memory fake and SQLite.
