# Page preview toolbar

## Context

HTTP entry points.

## Responsibilities

Provide the browser script for element selection in HTML previews.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
None.
<!-- END GENERATED: owned tables -->

## Public API

[Register](plugin.go) supplies the embedded script and HTML tag to the HTTP adapter. [Mount](routes/routes.go) exposes the script.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `http`
<!-- END GENERATED: allowed dependencies -->

## Invariants

The HTTP adapter validates the preview origin and access ticket. The script can load without the Web application.

## In-process state

The embedded script is immutable. Each registration supplies its own callback.

## Tests

[Plugin tests](plugin_test.go) check registration and script content. The router contract checks the public URL.
