# Web application

## Context

HTTP entry points.

## Responsibilities

Serve the compiled application, fonts and icons. Handle direct navigation to client routes.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

[Register](plugin.go) configures workspace framing. [Mount](routes/routes.go) binds public assets and the fallback.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
None.
<!-- END GENERATED: allowed dependencies -->

## Invariants

API and asset misses return 404. The workspace denies framing unless the deployment specifies frame ancestors.

## In-process state

The handler captures its frame policy at startup and reads files from the deployment directory.

## Tests

[Registration tests](plugin_test.go) check that the host receives the configured frame policy exactly once. Router tests exercise [static assets](../http/router/static_assets_http_contract_test.go) and [workspace framing](../http/router/router_more_test.go).
