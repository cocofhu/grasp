# Context handoff

## Context

Solo and sessions.

## Responsibilities

Prepare the context transferred when a conversation switches Agent execution sessions.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

The handoff contract builds the transfer data consumed by the runtime.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
None.
<!-- END GENERATED: allowed dependencies -->

## Invariants

The new session receives the context prepared for its corresponding turn.

## In-process state

Handoff inputs are scoped to the transfer.

## Tests

Run `go test ./internal/handoff/...` from `server/`.
