# Onboarding

## Context

First installation and setup retries.

## Responsibilities

Configure the default Assistant with an explicit model binding and seed browser MCP settings.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

The [module factory](module.go) wires the [onboarding contract](api/onboarding.go) to the Agent catalog and model configuration reader.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `agentcatalog`
- `modelconfig`
- `runtime`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Validate all selected model references before writing settings. Setup only provisions Assistant. A retry preserves an existing Assistant’s model and custom files. The response reports when a customized Assistant kept its saved language.

## In-process state

The Agent catalog persists the Assistant and shared settings. The wizard keeps its draft in the browser.

## Tests

Run `go test ./internal/onboarding/...` from the repository root. The HTTP contracts run with the handler suite.
