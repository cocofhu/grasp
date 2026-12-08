# Notification module

Notification lists completed and failed workflow runs for the signed-in account. It owns the `notification_reads` and `notification_baselines` tables. Run owns the terminal-run query and provides the fields used by the inbox through `run/api.NotificationRunReader`.

- `api` defines the notification view, service methods and validation errors.
- `internal/store` reads the account baseline and existing markers and preserves insert-ignore on the existing unique constraints.
- `Service` orders items by approximate completion time and run ID, then applies the read filter and pagination. The filtered total and inbox-wide read counts are computed before paging.

First access establishes the account baseline. Runs finishing at or before that time count as read without a marker. Mark-all scans unread runs in the same order as the inbox and writes one marker at a time. The existing unique constraints serialize duplicate inserts. The module uses the existing database handle, registration sequence and transaction boundaries.

`GET /api/notifications`, `POST /api/notifications/read` and `POST /api/notifications/read-all` are documented in `server/openapi.yaml`. The Gin router continues to own session middleware, origin checks and drain behavior.
