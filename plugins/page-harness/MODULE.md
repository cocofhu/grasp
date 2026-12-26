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

[Register](plugin.go) supplies the embedded script and HTML tag to the HTTP adapter. [Mount](routes/routes.go) exposes the script and registers the optional [drawer](embed/MODULE.md).

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `http`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Picking works without Web. Only a product with both plugins installs the drawer, its tables and its routes.

## In-process state

The embedded script is immutable. Each registration supplies its own callback.

## Tests

[Plugin tests](plugin_test.go) check registration and script content. The router contract checks the public URL.
