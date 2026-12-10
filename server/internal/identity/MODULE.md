# Identity

## Context

Shared platform services.

## Responsibilities

Identity manages initial installation, accounts, browser sessions, workflow API keys, and user SSH public keys.

## Owned tables

<!-- BEGIN GENERATED: owned tables -->
- `Account`
- `Installation`
- `Session`
- `UserSSHKey`
- `WorkflowAPIKey`
<!-- END GENERATED: owned tables -->

Identity owns the installations, accounts, sessions, workflow_api_keys, and user_ssh_keys SQL rows. Tables live in internal/store. The serverschema registry assembles them through schema in the original order. First startup writes the installation seed after initializing Workspace and before sealing the schema baseline.

## Public API

The composition root uses Identity to assemble installation, session, and account contracts, together with the workflow and SSH key services. HTTP entry points live in httpapi. The workflow Bearer middleware lives in httpapi/apikey.

### Callers

- HTTP and the browser proxy use the existing origin checks, cookies, login limits, and session context. Connection checks use the original polling, timeout, and closure conditions.
- The workflow API key management entry points validate the workflow and use Identity's key contract. The Workflow owner supplies the existence query. Separate Bearer middleware accepts tokens for the corresponding workflow.
- Identity uses the platform's SSH public key parser. The composition root passes the Identity public key authorization result to the existing SSH gateway. Revocation closes connections with the corresponding fingerprint.

## Allowed dependencies

<!-- BEGIN GENERATED: allowed dependencies -->
None.
<!-- END GENERATED: allowed dependencies -->

## Invariants

Account revisions govern session revocation. During installation, consuming the installation code, creating the first administrator, and creating the session share one transaction. Account changes use the original revision lock. Account updates and session removals commit together. Plaintext tokens are only exposed at issuance.

## In-process state

Initialization and runtime share the installation identifier. Connection and session validation use the existing authorization state.

## Tests

Run go test ./internal/identity/... from server/. SQLite and the in-memory implementation run the same session contracts. The 40 handler HTTP goldens cover the actual routes and existing Bearer rejection cases. The SQLite, MySQL, and PostgreSQL snapshots in database check the schema and live initialization behavior.
