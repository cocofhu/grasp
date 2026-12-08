# Onboarding

## Context

Queries and onboarding for first installation and Agent team provisioning.

## Responsibilities

Configure the built-in Agents, publish the default workflow, create workflows from the baseline, and report provisioning progress for teams.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

The [module factory](module.go) wires the [onboarding contract](api/onboarding.go) and [team contract](api/team.go) to the existing Agent, model configuration, workflow, workspace and project owners.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `agentcatalog`
- `modelconfig`
- `project`
- `runtime`
- `workflow`
- `workspace`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Repeated setup reuses the existing Agents and workflow. A baseline workflow requires the configured role set. Publication and its compensation retain their original order.

## In-process state

The team service owns provisioning sessions, progress events and retry requests behind its mutex. The Agent and workflow owners persist the resources created during setup.

## Tests

Run `go test ./internal/onboarding/...` from `server/`. The HTTP contracts run with the handler suite.
