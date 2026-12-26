# Browser

## Context

HTTP entry points.

## Responsibilities

Connect browser desktop and preview controls to the current sandbox and deliver inspection results.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

The browser registry and service own the desktop and inspection handles. HTTP handlers authorize and pass the selected preview.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
None.
<!-- END GENERATED: allowed dependencies -->

## Invariants

Browser operations use the registered target and keep its cancellation and closure conditions.

## In-process state

The registry tracks active browser connections and cancellations.

## Tests

Run `go test ./plugins/desktop-browser/browser/...` from the repository root.
