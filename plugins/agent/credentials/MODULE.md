# Credential

## Context

Agents and models.

## Responsibilities

Credential owns installation credential validation, encrypted persistence, device authorization sessions, and explicitly selected credentials used at runtime. The [schema](schema/schema.go) registers the credentials table at installation.

[`httpapi`](httpapi/device_routes.go) serves GitHub and Codex device login. The application HTTP layer supplies the signed-in owner, audit attribution and shared credential error mapping. Device services return the masked credential view for a completed poll.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `Credential`
- `CredentialKey`
- `DeviceLogin`
<!-- END GENERATED: owned tables -->

## Public API

- `api` provides credential inputs and redacted views, projections for model resolution, and Codex renewal records. The runtime resolution port decrypts the selected value internally.
- `api/device` provides service interfaces, results, session states, and errors for both device authorization flows.
- [Codex login renewal](../codexlogin/MODULE.md) runs in Agent. Credential provides reads and compare-and-swap writes. Successful renewal notifies running instances.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
- `audit`
<!-- END GENERATED: allowed dependencies -->

## Invariants

- `internal/app` preserves purpose validation, alias checks, GitHub account lookup, SSH known_hosts handling, and revision rules. `internal/store` owns credential queries and conditional writes.
- Lifecycle orchestrates the credential removal unit of work. In that transaction, Credential validates status and determines whether to clear model connections. It deletes the credential after the connection cleanup. After commit, callers perform the existing Codex cleanup.

## In-process state

Replicas share encrypted GitHub and Codex device requests in the installation database. Each provider and owner has an independent session limit. A time-limited lease serializes provider polls. Only its holder can record backoff or consume the request, and cancellation removes it on all replicas. Offline key rotation also rewraps pending requests.

## Tests

- `credentialtest` supplies test records and device authorization fixture data. Entry tests cover successful and failed responses, redacted authorization results, revisions after revoke and clear, deletion, and replay.
- Run `go test ./plugins/agent/credentials/...` from the repository root.
