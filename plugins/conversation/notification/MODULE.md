# Notification module

## Context

Shared platform services.

## Responsibilities

The inbox lists the signed-in account’s closed and failed sessions. The [session projection](../records/internal/store/notification.go) restricts rows to the account and terminal states. The [inbox store](internal/store/inbox.go) joins those rows with the account's markers. A single read snapshot supplies global counts and the requested page. Sorting uses the closure time, falling back to the last update and then creation time, with descending session ID as the tie breaker. SQLite compares whole seconds in UTC and retains the original fractional precision.

First access establishes the account baseline. Older items count as read. A single read request includes `sessionId`. The service checks ownership and terminal status before writing a marker. Mark-all records the restart count and completion time of each unread run in one statement. The unique account and session key makes repeat writes idempotent. The restart count orders runs even when two controllers report the same finish time or a clock moves backwards. Only timestamps within the same run are compared. Retiring a workspace can fence old writers without starting another run. MySQL and PostgreSQL use the database clock for the initial baseline and completion writes. Embedded SQLite retains the process clock’s fractional precision.

The [HTTP adapter](httpapi/notifications.go) serves `GET /api/notifications`, `POST /api/notifications/read` and `POST /api/notifications/read-all` behind the browser session middleware. The service returns the session states `closed` and `error`. The HTTP adapter maps them to the existing wire values `completed` and `failed`. A closed session can include a manual stop.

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
