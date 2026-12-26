# SSH gateway entry

## Context

External SSH access to project sandboxes.

## Responsibilities

Authenticate SSH clients and connect them to the authorized sandbox.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

The [server](server.go) owns the listener, host key, connection limits and channel policy. `Authorizer` resolves a registered public key. `ExternalSessions` checks the target, acquires a [lease](../api/sshaccess/lease.go) for the authenticated user and records activity.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
None.
<!-- END GENERATED: allowed dependencies -->

## Invariants

Check both the key and sandbox access before acquiring a lease. The forward only opens allowed channels and reports when the upstream ends. The [lease owner](../manager/resident/sandbox_external_sessions.go) renews the hold and enforces the forwarding deadline. Key revocation, lost access, renewal failure and either peer disconnecting all end the connection and release its hold.

## In-process state

The listener tracks active connections and login limits.

## Tests

Run `go test ./plugins/sandbox/ssh` for local client and proxy tests. Run `go test ./plugins/sandbox/manager/resident -run 'TestSSH|TestDialSSH'` for lease timing, ownership and cleanup.
