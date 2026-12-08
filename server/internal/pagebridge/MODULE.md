# Page bridge

## Context

Artifacts, previews, and tools.

## Responsibilities

Forward scoped Agent page operations between tools and the browser session.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

The page bridge hub connects an Agent operation to its active browser subscriber.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
None.
<!-- END GENERATED: allowed dependencies -->

## Invariants

Messages carry the original session and correlation identifiers.

## In-process state

The hub tracks live subscribers and in-flight operations.

## Tests

Run `go test ./internal/pagebridge/...` from `server/`.
