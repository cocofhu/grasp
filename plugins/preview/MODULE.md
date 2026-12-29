# Preview

## Context

Artifacts, previews, and tools.

## Responsibilities

Register app previews and user feedback for an authenticated chat. HTTP and MCP resolve the same session, project and current sandbox. Artifact pins are independent of app registrations and are handled by the Artifact plugin. Each chat can register its own application port or external URL. The shared registration is authoritative across controllers.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `PreviewAccessGrant`
- `PreviewIssue`
- `PreviewPolicy`
- `PreviewShot`
- `PreviewShotCleanup`
- `SessionPreviewPort`
<!-- END GENERATED: owned tables -->

## Public API

The [plugin](plugin.go) provides [feedback](api/feedback.go) during registration and opens [proxy access](api/access.go) after project recovery. The [tool provider](tools/tools.go) checks the live token and the current grant before dispatching `set_preview` to the [registration service](registration.go). HTTP reads the same service. Desktop Browser can bind an optional display through `preview.desktop`. The [address providers](internal/address/SEAM.md) are private to Preview. [Binding resolution](bindings.go) maps the allocation authorized by the session service to a preview target. The drawer requires a running allocation.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `agentcatalog`
- `conversation`
- `sandbox`
<!-- END GENERATED: allowed dependencies -->

## Invariants

A registration replaces only its own session’s entry in one transaction. Port registrations require a reachable service and an independent listener. Private sessions can open the desktop after commit. Project conversations use a sandboxed frame and a login-bound asset grant instead of an anonymous location. Their registrations never move the shared desktop browser. The selected chat determines Agent permissions. The browser controls the preview interface language. The preview drawer checks the authenticated owner and the active resident. Feedback remains in the selected conversation.

## In-process state

Preview registrations and feedback survive process restarts. The proxy uses only the registered sandbox and port. For each request the [application transport](application.go) resolves the pool-qualified sandbox and current launch. The probe and HTTP or WebSocket request open independent Application streams on that launch. Each dial checks that the registration ID, chat, sandbox and port still match. The loopback authority is only used in HTTP headers. External URLs stay in the browser. The stored proxy URL includes the app entry path and query. The current Runner policy supplies the standalone origin. A late probe can update health only for its own registration ID, even if a newer preview uses the same port.

A capture worker claims a registration by attempt ID and lease expiry. After an interrupted capture, another controller can claim the same expired attempt without recreating a cleared row. Each persistent blob has a cleanup entry before its first write. Publication removes those entries in the same transaction that retires the previous image set. Cleanup retries run independently of project page reads.

## Tests

Run `go test ./plugins/preview/...`, `go test ./cmd/grasp -run '^TestPreviewRestartAndIsolation$'` and `go test ./plugins/http/handlers -run '^Test(PreviewAddressRoundTrip|PreviewApplicationStreams|SetPreviewReplacementPreservesPinnedArtifact)$'` from the repository root.
