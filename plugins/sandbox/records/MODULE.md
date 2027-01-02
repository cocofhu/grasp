# Sandbox

## Context

Sandbox and execution.

## Responsibilities

The [record store](internal/store/records.go) tracks project allocations, capacity, recovery points and container logs. Admission requires both a project ID and an owner. Both columns are non-null. One unique project ID selects the allocation across starts, pauses and provider restarts. The owner is checked before a guest connection is exposed. Each chat selects its own model, tools and directory.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `Sandbox`
- `SandboxLog`
- `SandboxMetricBucket`
- `SandboxProjectService`
<!-- END GENERATED: owned tables -->

## Public API

[Project records](internal/store/project.go) support allocation, guarded retry and observed pause. [Recovery records](internal/store/recovery.go) persist save and release intent. The [resident contract](api/record/resident.go) exposes the allocation to lifecycle callers. The [resident service](../manager/MODULE.md) coordinates these operations with the gateway. The desktop and proxy entry points read [connection records](api/connections.go).

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
None.
<!-- END GENERATED: allowed dependencies -->

## Invariants

Startup probes recheck the resident ID, gateway name, running state and recovery flags before updating the advertised services or publishing a failure. A response for an earlier allocation cannot replace the current one.

The resident stores the ACP and IDE capabilities of the last successful allocation. Adapter hosts and ports stay with the controller that opened them. The start state determines whether a failed reservation can be retried. Retrying clears the old service flags.

Admission reserves capacity in the same transaction that inserts a guest. Recovery checks the current writer and quota under the admission lock, then reserves in that same transaction. Only the current writer may return the slot. A delayed rollback from another controller leaves it occupied. The [start record](internal/store/start.go) keeps an uncertain initial allocation in quota while the gateway is being checked. A confirmed unallocated project releases its slot. Retrying it reserves capacity under the same lock and rotates the reservation name, so delayed results cannot settle a new attempt. Previously running guests require recovery. A save commits its verified point before workload release. A failed release retains the intent and its saved point. Withdrawing a file release restores the original running state and retires the rejected point under the same writer lease. Stopping a chat has no effect on the allocation.

Ordinary sweeps skip unbound rows. If a creation response arrives after
its project has released or replaced the reservation, a separate late-start
record pins the gateway ID. Its reserved project key contains the original
correlation name. Its owner is empty, so it has no project access and is
excluded from user inventories. It consumes a slot until the startup
reconciler confirms that the exact guest is gone.

[Bootstrap grants](internal/store/bundles.go) share the resident lease row and its primary clock. Publishing commits a set of exact digests and sizes after every [object](internal/store/bundle_objects.go) has been verified. The publisher returns references only after the grant update affects exactly one resident and the transaction commits. The project, owner and allocation secret remain bound when the gateway replaces the reservation name. A retry rotates the secret. Grants neither block workspace operations nor advance the allocation heartbeat.

The installation's bootstrap prefix groups content by the next half-hour boundary after grant expiry. No live grant points into a retired group. Sweeps can safely retry deletes after a crash, including uploads whose SQL publication failed. Revoking a grant leaves other readers of the same object intact.

## In-process state

The resident service in Sandbox operations owns the capacity lock, resident
locks and live connection registry.

## Tests

Run `./scripts/with-test-postgres.sh go test ./plugins/sandbox/records/...` from the repository root. The in-memory and PostgreSQL stores share a contract for reservations, state transitions, capacity and archived output.
