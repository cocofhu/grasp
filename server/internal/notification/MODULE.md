# Notification module

## Context

Shared platform services.

## Responsibilities

Notification lists completed and failed workflow runs for the signed-in account. It owns the `notification_reads` and `notification_baselines` tables. Run owns the terminal-run query and provides the fields used by the inbox through `run/api.NotificationRunReader`.

- `api` defines the notification view, service methods and validation errors.
- `internal/store` reads the account baseline and existing markers and preserves insert-ignore on the existing unique constraints.
- `Service` orders items by approximate completion time and run ID, then applies the read filter and pagination. The filtered total and inbox-wide read counts are computed before paging.

First access establishes the account baseline. Runs finishing at or before that time count as read without a marker. Mark-all scans unread runs in the same order as the inbox and writes one marker at a time. The existing unique constraints serialize duplicate inserts. The module uses the existing database handle, registration sequence and transaction boundaries.

`GET /api/notifications`, `POST /api/notifications/read` and `POST /api/notifications/read-all` are documented in `server/openapi/paths/notification.yaml`. [`httpapi`](httpapi/notifications.go) serves them; the HTTP layer passes in the session account and the API error format, and the Gin router keeps the session middleware, origin checks, drain behavior and registration order.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `NotificationBaseline`
- `NotificationRead`
<!-- END GENERATED: owned tables -->

## Public API

Consumers use the `api` notification view and read-marker operations.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `solo`
<!-- END GENERATED: allowed dependencies -->

## Invariants

The first baseline and account markers preserve the existing unique constraints and paging behavior.

## In-process state

The notification store holds the supplied database handle.

## Tests

Run `go test ./internal/notification/...` from `server/`.
