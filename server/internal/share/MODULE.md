# Sharing

## Context

Artifacts, previews, and tools.

## Responsibilities

Share issues single-use preview tickets and bearer credentials for authenticated Solo and workflow drawers.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `EmbedSession`
- `EmbedTicket`
- `GateShareLink`
- `GateShareNonce`
- `GateSharePreviewTicket`
- `GateShareVisitorConversation`
<!-- END GENERATED: owned tables -->

The schema registry also recognizes historical sharing records until the upgrade migration removes them.

## Public API

The composition root calls EmbeddingFor to supply the [embedding contract](api/embed.go). A ticket binds one username, run, Solo node and browser origin. The HTTP layer checks that this user still controls the same resident at the time of each request.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
None.
<!-- END GENERATED: allowed dependencies -->

## Invariants

### Tables and transactions

Only the hashes of random tickets and bearer tokens are stored. Ticket consumption and session creation share a transaction, so an insert failure leaves the ticket usable. Public and retired credentials cannot be redeemed or used as sessions.

## In-process state

All replicas use the database to resolve tickets and sessions.

## Tests

The memory and SQLite implementations share the single-use and scope contract. SQLite tests also cover pre-upgrade credentials, expiry and failed redemption.
