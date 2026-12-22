# SSH gateway entry

## Context

HTTP entry points.

## Responsibilities

Authenticate SSH clients and connect them to the authorized sandbox.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

The server owns listener, host key, rate limit, and proxy handling. Identity supplies authorized SSH keys.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
None.
<!-- END GENERATED: allowed dependencies -->

## Invariants

Client authorization preserves the existing fingerprint matching and closes the corresponding connections after revocation.

## In-process state

The listener tracks active connections and login limits.

## Tests

Run `go test ./internal/sshgateway/...` from the repository root.
