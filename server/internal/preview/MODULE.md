# Preview

## Context

Artifacts, previews, and tools.

## Responsibilities

Register app previews and user feedback for an authenticated chat. HTTP and MCP resolve the same session, project and current sandbox. The session owns its pinned artifact and preview registration. A new preview in a sibling chat uses its own published port when the project injector is occupied.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `PreviewIssue`
- `SessionPreviewPort`
<!-- END GENERATED: owned tables -->

## Public API

The Preview contracts live in `api`. [Binding resolution](bindings.go) combines the session and sandbox read interfaces. It checks the user, project and live allocation before returning a preview target.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `agentcatalog`
- `conversation`
- `sandbox`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Only the current session binding can set a preview. Agent permissions and language come from the selected chat. The preview drawer checks the authenticated owner and the active resident. Feedback remains in the selected conversation.

## In-process state

Preview registrations and feedback survive process restarts. The proxy uses only the registered sandbox and port. On each request the [runtime interface](registry.go) resolves the live endpoint and checks the upstream marker for switched injectors. A missing resolution returns an error without probing the saved host.

## Tests

Run `go test ./internal/preview/...` from `server/`.
