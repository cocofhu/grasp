# Plugin kernel

## Context

Standard-library mechanisms for compiled plugins.

## Responsibilities

Register and start plugins, manage cancellation and cleanup, read typed environment values, classify failures and render caller-owned catalogs.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

Use [registry](registry), [lifecycle](lifecycle), [scope](scope), [config](config), [errors](errors) and [i18n](i18n). The host owns process settings, logging and schema assembly.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
None.
<!-- END GENERATED: allowed dependencies -->

## Invariants

Only kernel packages and the Go standard library may enter the kernel dependency graph. Plugin-specific codes, text, settings and data types stay in the plugin.

## In-process state

Each host owns its hooks and slots. Linked error packages contribute checked identifiers and kinds. Translation catalogs belong to callers and have no global registration.

## Tests

Run `go test ./kernel/... ./internal/archguard` from the repository root.
