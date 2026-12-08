# Onboarding

## Context

Queries and onboarding.

## Responsibilities

Create and update the existing onboarding team, baseline workflow, and Solo setup.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

Onboarding uses Agent catalog templates and the existing workflow and model configuration entry points.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `agentcatalog`
- `credential`
- `modelconfig`
- `project`
- `runtime`
- `workflow`
- `workspace`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Restarts and repeated setup use the existing Agent identity and workflow state. A baseline workflow requires the configured role set.

## In-process state

Setup persists its Agents and workflow through their owners.

## Tests

Run `go test ./internal/services -run 'Test.*Onboarding|Test.*Baseline'` from `server/`.
