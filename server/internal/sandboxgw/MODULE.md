# Sandbox gateway client

## Context

Sandbox and execution.

## Responsibilities

Provide gateway, SSH, and browser transport clients for sandbox operations.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

The client exposes sandbox lifecycle calls and the shared remote connection and workspace archive operations.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
None.
<!-- END GENERATED: allowed dependencies -->

## Invariants

Existing gateway identifiers and connection settings bind calls to their sandbox.

## In-process state

Connection clients and archive operations reuse their current gateway configuration.

## Tests

Run `go test ./internal/sandboxgw/...` from `server/`.
