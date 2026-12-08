# Sharing

## Context

Artifacts, previews, and tools.

## Responsibilities

Share manages human gate and review links, app preview shares, visitor conversations, and embedded drawer tickets and sessions.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `EmbedSession`
- `EmbedTicket`
- `GateShareLink`
- `GateShareNonce`
- `GateSharePreviewTicket`
- `GateShareVisitorConversation`
<!-- END GENERATED: owned tables -->

The SQL tables are `gate_share_links`, `gate_share_visitor_conversations`, `gate_share_nonces`, `gate_share_preview_tickets`, `embed_tickets`, and `embed_sessions`. Table definitions live in `internal/store`. The composition root registers them in the original order through [schema.Tables](schema/schema.go).

## Public API

The composition root uses `share.New` to wire the [links](api/links.go), [nonce and preview tickets](api/tickets.go), and [embedded sessions](api/embed.go) contracts. Engine uses `VisitorsFor` to bind [visitor conversations](api/visitor.go) and handles turns, history, and connections in the execution layer. The existing entry routes enforce session authorization, origin checks, and rate limits. [HTTP adapters](httpapi/) and [presentation projections](presentation/) produce public responses. Link tokens, tickets, and session credentials use their existing issuance entry points and authorization scopes.

Run supplies reads bound to the original run, gate, and review iteration, including effective node capabilities after takeover. An injected audit writer records events after the existing commit boundary, with the original handling for write failures.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `audit`
- `run`
<!-- END GENERATED: allowed dependencies -->

## Invariants

### Tables and transactions

Visitor conversations use the original file serialization for messages and remain isolated by link and lane.

Creation and reissuance read the binding, then revoke links for the same instance and insert the new link in Share's transaction. Approval and confirmation keep their own activity checks, nonce consumption, link compare-and-swap, and failure paths. Revocation and consumption keep the existing invalidation callbacks and connection closure order.

Preview tickets support reconnecting while valid. API renewal remains bound to the original share. Drawer tickets can be redeemed once. Redemption and session creation share a transaction, and a failed session write rolls back redemption. Invalidation closes the corresponding preview connections and cleans up credentials derived from the share.

## In-process state

Preview connections are associated with the originating share so invalidation can close the corresponding connections. Visitor conversation messages persist in file storage.

## Tests

Run `go test ./internal/share/...` from `server/`. The in-memory and SQLite implementations share the embedded session contract for lifetimes, claim scope, one-time redemption, and isolation when revoking links. Share SQL and access tests live with the implementation. The HTTP goldens live in `internal/handlers`.
