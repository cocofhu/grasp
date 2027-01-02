# Preview drawer credentials

## Context

Artifacts, previews, and tools.

## Responsibilities

Issue and exchange single-use tickets, persist bearer sessions and authenticate requests to the preview drawer.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `EmbedSession`
- `EmbedTicket`
<!-- END GENERATED: owned tables -->

## Public API

[Install](../parts/embed/install.go) connects the [HTTP drawer](drawer.go) to the credential store. The [store](store.go) implements the [ticket and session contract](api/embed.go). A ticket binds one username, conversation and browser origin. The drawer checks the live sandbox binding on requests and during WebSocket connections.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `http`
<!-- END GENERATED: allowed dependencies -->

## Invariants

### Tables and transactions

Only the hashes of random tickets and bearer tokens are stored. Ticket consumption and session creation share a transaction, so an insert failure leaves the ticket usable. Only conversation credentials can authorize a drawer.

## In-process state

All replicas use the database to resolve tickets and sessions.

## Tests

The memory and PostgreSQL implementations share the single-use and scope contract. PostgreSQL tests also cover unsupported scopes, expiry and failed redemption.
