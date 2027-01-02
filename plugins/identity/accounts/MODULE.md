# Identity

## Context

Shared platform services.

## Responsibilities

Identity manages first administrator setup, accounts, browser sessions and user SSH public keys.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `Account`
- `Session`
- `UserSSHKey`
<!-- END GENERATED: owned tables -->

The schema registry obtains the accounts, sessions and user_ssh_keys models from `schema.Tables()`. An empty accounts table means the first administrator is still required.

## Public API

The composition root wires setup, session, account and SSH key services into the HTTP adapters in `httpapi`.

### Callers

- HTTP and the browser proxy use the existing origin checks, cookies, login limits, and session context. Connection checks use the original polling, timeout, and closure conditions.
- Identity uses the platform's SSH public key parser. The composition root passes the Identity public key authorization result to the existing SSH gateway. Revocation closes connections with the corresponding fingerprint.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
None.
<!-- END GENERATED: allowed dependencies -->

## Invariants

The setup command stores a digest in Redis for 30 minutes. Issuing a new code replaces the digest. Replicas serialize setup with a short Redis lease. Creating the first administrator, recording the audit event and issuing the session share a SQL transaction. A successful setup removes the digest. The presence of an account prevents reuse even after Redis restarts.

Disabling an active administrator or removing their role takes a separate Redis lease while checking for another active administrator. Each transaction checks ownership before commit. Account versions prevent concurrent writes to the same account from overwriting one another. Changes, audit events and session removals commit together.

## In-process state

HTTP requests carry the authenticated username. Session validation checks the active account and its current version in the database.

## Tests

Run `./scripts/with-test-postgres.sh go test ./plugins/identity/accounts/...` from the repository root. PostgreSQL and the in-memory implementation share the session contract tests. The database suite checks initialization and schema snapshots for MySQL and PostgreSQL.
