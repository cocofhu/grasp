# Artifact

## Context

Artifacts, previews, and tools.

## Responsibilities

Store chat artifacts and revisions, open files within their authorized scope and deliver selected revisions to their originating turns.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `Artifact`
- `ArtifactDelivery`
- `ArtifactVersion`
<!-- END GENERATED: owned tables -->

## Public API

[Service contract](../../internal/conversationwire/artifact/api/service.go), [DTOs](../../internal/conversationwire/artifact/api/types.go), [delivery queries](../../internal/conversationwire/artifact/api/delivery_query.go), and [reference queries](../../internal/conversationwire/artifact/api/references.go). `New` wires the database implementation. `API()` provides the service contract. MCP assembles its adapters from the public contracts. Artifact REST handlers and shared file responses live in [httpapi](httpapi/).

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
None.
<!-- END GENERATED: allowed dependencies -->

See the [module manifest](../../modules/artifact.json) for the dependencies. [Artifact names](../../internal/conversationwire/artifact/api/names.go) defines the filename and kind rules used by storage and MCP. The [file revision service](internal/app/file_revisions.go) owns the storage operations for saving and opening a version. The [HTTP handler](../../internal/handlers/serve_artifact_file.go) serves the selected revision. [File delivery](../../internal/sandboxops/file_delivery.go) coordinates the receipt and conversation reply. [Cross-module transactions #1474](https://github.com/cocofhu/grasp/issues/1474)

## Invariants

The MCP namespace is the session ID. The catalog and reference picker restrict reads to the authenticated owner. File exports resolve relative paths from the active workspace.

An artifact retains its ID across revisions. Saving a file locks its owning conversation before reading and updating the named record. The delivery transaction inserts a revision receipt and appends it to the originating reply together. A duplicate delivery returns the existing receipt.

## In-process state

Each service instance holds the file size limit supplied by the composition root. Artifact records, revisions, and deliveries persist in the database and file store.

## Tests

Run `go test ./plugins/artifact/...` from the repository root. `artifacttest` runs the same contract against the in-memory fake and SQLite.
