# Preview

## Context

Artifacts, previews, and tools.

## Responsibilities

Register app previews and user feedback for an authenticated chat. HTTP and MCP resolve the same session, project and current sandbox. Artifact pins are independent of app registrations and are handled by the Artifact plugin. Each chat can register its own application port or external URL. The shared registration is authoritative across controllers.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `PreviewIssue`
- `SessionPreviewPort`
<!-- END GENERATED: owned tables -->

## Public API

The Preview contracts live in `api`. [Binding resolution](bindings.go) maps the allocation authorized by the session service to a preview target. The drawer and artifact workspace require a running allocation.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `agentcatalog`
- `conversation`
- `sandbox`
<!-- END GENERATED: allowed dependencies -->

## Invariants

Only the current session binding can set a preview. The selected chat determines Agent permissions. The browser controls the preview interface language. The preview drawer checks the authenticated owner and the active resident. Feedback remains in the selected conversation.

## In-process state

Preview registrations and feedback survive process restarts. The proxy uses only the registered sandbox and port. On each request the [runtime interface](registry.go) resolves and probes the live endpoint. The local address stays with that request. A late probe can update health only for its own registration ID, even if a newer preview uses the same port.

## Tests

Run `go test ./plugins/agent-loop/preview/...` from the repository root.
