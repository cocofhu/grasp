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

Every Server opens a dedicated Redis client for GitHub and Codex device requests. Replicas share encrypted requests by installation, provider and owner. WATCH and conditional transactions serialize lease acquisition and completion. No Redis connection is held during provider I/O. Cancellation removes the request across replicas. After offline key rotation, start a new device login. Before the SQL write, the lease holder stages the encrypted authorization result for two minutes. A takeover resumes that write using the reserved credential ID or the original secret revision. Committed credentials remain in SQL.

## Tests

- `credentialtest` supplies test records and device authorization fixture data. Entry tests cover successful and failed responses, redacted authorization results, revisions after revoke and clear, deletion, and replay.
- Run `go test ./plugins/agent/credentials/...` from the repository root.
