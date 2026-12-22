# Notification module

## Context

Shared platform services.

## Responsibilities

The inbox lists the signed-in account’s closed and failed sessions. The [session query](../records/internal/store/notification.go) supplies titles, status and timestamps in descending order of last update and session ID. The service computes read counts before filtering and pagination.

First access establishes the account baseline. Older items count as read. A single read request includes `sessionId`. The service checks ownership and terminal status before writing a marker. Mark-all reads the account’s unread items on the server. A unique account and session key makes repeat writes idempotent.

The [HTTP adapter](httpapi/notifications.go) serves `GET /api/notifications`, `POST /api/notifications/read` and `POST /api/notifications/read-all` behind the browser session middleware.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `NotificationBaseline`
- `NotificationRead`
<!-- END GENERATED: owned tables -->

## Public API

Consumers use the `api` notification view and read-marker operations.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `conversation`
<!-- END GENERATED: allowed dependencies -->

## Invariants

The first baseline and account markers preserve the existing unique constraints and paging behavior.

## In-process state

The notification store holds the supplied database handle.

## Tests

Run `go test ./plugins/conversation/notification/...` from the repository root.
