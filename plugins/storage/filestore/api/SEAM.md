# File payload storage

## Capability

Store immutable payload bytes by SHA-256 digest in a shared namespace or a
workspace archive. Readers support byte ranges. The `platform` module owns the
`filestore` seam in `architecture.json`.

## Roles

| Role | Package or file | Responsibility |
| --- | --- | --- |
| Definition | [`filestore/api`](backend.go) | Backend, provider names, registry, and the closed-store error |
| Provider | [`filestore/local`](../local/store.go) | Local filesystem, atomic publication, locking, and archive directories |
| Consumer | [`filestore`](../store.go) | Validate reference formats and archive scope, then delegate byte operations |

[`filestore/module.go`](../module.go) registers and selects `local` when the
payload store opens. The database passes the existing payload directory.
Storage binds attachments and sandbox backups to scoped local or S3 object stores. The Artifact
module opens authorized payloads for HTTP, MCP and ZIP, and Workspace Changes
uses the archive namespace for baselines and cleanup. GORM serializers retain
their existing names and reference encoding.

A provider receives canonical workspace archive IDs and lowercase hex digests
from `filestore`. An empty archive ID means the shared namespace. `Put` resolves
the write's archive once the payload is ready to publish and returns the archive
ID, digest, and byte count after publication. The local provider resolves it
after syncing and closing the temporary file and computing its digest. A zero
limit leaves the input unbounded. `Close` fences new archive mutations and
prevents in-flight writes from publishing afterward. Committed payloads remain
readable.

## Contract tests

[`filestoretest.RunContractTests`](../filestoretest/contract.go) checks byte
counts, digests, random access, namespace isolation, repeated archive removal,
read failures, size limits, cancellation, and publication after close.
`TestLocalBackendContract` runs those cases against the filesystem provider.
`TestRegisteredBackendsRunContract` runs the same cases for every registered
factory and requires the local provider to be present.

## Add a provider

1. Implement `api.Backend` in a separate provider package.
2. Add a typed key to `api`, register the factory in `filestore/module.go`, and
   declare the package under the `filestore` seam in `architecture.json`.
3. Call `filestoretest.RunContractTests` from the provider package's tests.
   Run the registration test and archguard so the new factory is covered.
4. Update the provider table with the selection and any configuration.
