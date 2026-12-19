# Onboarding

## Context

Queries and onboarding for first installation and Agent team provisioning.

## Responsibilities

Configure built-in Agents and shared MCP settings. The team provisioning service reports progress and supports retries.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

The [module factory](module.go) wires the [onboarding contract](api/onboarding.go) and [team contract](api/team.go) to the Agent catalog, model configuration reader and installation profile.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `agentcatalog`
- `installation`
- `modelconfig`
- `runtime`
<!-- END GENERATED: allowed dependencies -->

## Invariants

The service validates the selected roles and model configurations before saving the team. Repeating setup keeps existing team Agents and adds missing ones. The Conversation initialization result reports whether the saved language was retained.

## In-process state

The team service owns provisioning sessions, progress events and retry requests behind its mutex. The Agent catalog persists the selected Agents and shared settings.

## Tests

Run `go test ./internal/onboarding/...` from `server/`. The HTTP contracts run with the handler suite.
