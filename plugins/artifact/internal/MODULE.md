# Artifact

## Context

Artifacts, previews, and tools.

## Responsibilities

Store chat artifacts and revisions, open files within their authorized scope and deliver selected revisions to their originating turns.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `Artifact`
- `ArtifactDelivery`
- `ArtifactRegistration`
- `ArtifactShare`
- `ArtifactVersion`
<!-- END GENERATED: owned tables -->

## Public API

[Service contract](../../conversation/records/api/attachments/service.go), [DTOs](../../conversation/records/api/attachments/types.go), [delivery queries](../../conversation/records/api/attachments/delivery_query.go), and [reference queries](../../conversation/records/api/attachments/references.go). `New` wires the database implementation. `API()` provides the service contract. MCP assembles its adapters from the public contracts. Artifact REST handlers and shared file responses live in [httpapi](../httpapi/).

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `conversation`
<!-- END GENERATED: allowed dependencies -->

See the [module manifest](../architecture.json) for the dependencies. [Artifact names](../../conversation/records/api/attachments/names.go) defines the filename and kind rules used by storage and MCP. The [file revision service](app/file_revisions.go) owns the storage operations for saving and opening a version. The [file response handler](../httpapi/file.go) serves the revision authorized by the catalog or reference route. [File delivery](delivery/file_delivery.go) coordinates the receipt and conversation reply. [Cross-module transactions #1474](https://github.com/cocofhu/grasp/issues/1474)

## Invariants

The MCP namespace is the session ID. The catalog and reference picker join the scoped ID and title relation supplied by Conversation in the caller’s transaction. The same relation limits counts, page selection, group expansion and individual ownership checks. The Runner opens paths under the bound Chat workspace. The Server accepts the resulting manifest and stream only on the Runner listener.

An artifact retains its ID across revisions. A preview pin selects an ID in the active chat and optionally a fixed revision. It creates no delivery and leaves the app registration unchanged. Saving a file locks its owning conversation before reading and updating the named record. Registration commits the revision and its receipt before delivery. Both receipts use the session, turn and operation ID. Delivery appends the exact revision and commits its receipt in the same transaction. A retry returns the original attachment and caption. A conflicting revision fails. Under the session lock each step checks the other receipt so a switch between input forms cannot repurpose an operation.

Direct shares are keyed by recipient, artifact ID and positive revision. The source and recipient must belong to the same user and project. The creator Chat is retained when a revision is archived. Incoming shares do not confer ownership. A user reference is independently authorized by its publication in the current conversation context. Session reads resolve the union on each request. The grid and `list_artifacts` merge origins by ID and revision before filtering and keyset pagination. The tool includes the reference source only when the current invocation has `read_reference`. The web reader resolves published references independently. A reference alone supports retrieval by its original handle. It does not confer a direct tool grant or access to the producer's other revisions.

## In-process state

Each service instance holds the file size limit supplied by the composition root. Artifact records, revisions, and deliveries persist in the database and file store.

## Tests

Run `./scripts/with-test-postgres.sh go test ./plugins/artifact/...` from the repository root. `artifacttest` runs the same contract against the in-memory fake and PostgreSQL.
