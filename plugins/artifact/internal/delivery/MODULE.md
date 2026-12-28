# Artifact delivery

## Context

Artifacts, previews, and tools.

## Responsibilities

Deliver a selected file revision to the active turn and publish its receipt, reply attachment and queue event in one transaction.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

The [plugin entry point](../../plugin.go) binds a [delivery service](../app/artifact_delivery.go) to the selected catalog, turn resolver, and reply writer.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `conversation`
- `turnqueue`
<!-- END GENERATED: allowed dependencies -->

## Invariants

[Publication](file_delivery.go) locks the receiving reply and verifies the current queue claim before inserting the receipt. Both workspace uploads and explicit revisions use the same operation receipt. A duplicate returns the original attachment without another reply or queue event. A failed write rolls back all changes.

## In-process state

Open streams and turn bindings are scoped to the request. The database holds delivery receipts.

## Tests

Run `go test ./plugins/artifact/internal/delivery`. The tests cover duplicate sends, turn changes and transactional rollback.
