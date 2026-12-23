# Chat commands

## Context

Conversation and sessions.

## Responsibilities

Parse chat input into typed commands for the existing chat entry points.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

The command types and parser are defined in `command.go`.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `conversation`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Command classification determines the context transitions offered to chat consumers.

## In-process state

Parsing keeps no mutable process state.

## Tests

Run `go test ./plugins/agent-loop/chatcmd/...` from the repository root.
