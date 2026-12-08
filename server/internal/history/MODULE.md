# Conversation history

## Context

Queries and onboarding.

## Responsibilities

Read conversation history for an authorized session, workflow context, or public embed.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

The history service reads authorized conversation projections from the owners recorded in the manifest.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `artifact`
- `mcp`
- `reference`
- `run`
- `sandbox`
- `solo`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Owned scopes are validated before reading stored conversations and applied references.

## In-process state

History reads the existing persisted transcripts and current caller scope.

## Tests

Run `go test ./internal/services ./internal/handlers` from `server/`.
