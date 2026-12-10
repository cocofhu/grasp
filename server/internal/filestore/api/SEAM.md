# File payload storage

## Capability

Store immutable payload bytes by SHA-256 digest in a shared namespace or a
workspace archive. Readers support byte ranges. The `platform` module owns the
`filestore` seam in `server/architecture.json`.

## Roles

| Role | Package or file | Responsibility |
| --- | --- | --- |
| Definition | [`filestore/api`](backend.go) | Backend, provider names, registry, and the closed-store error |
| Provider | [`filestore/local`](../local/store.go) | Local filesystem, atomic publication, locking, and archive directories |
| Provider | [`filestore/s3`](../s3/store.go) | S3-compatible bucket, range reads, archive prefixes, and optional signed GET |
| Consumer | [`filestore`](../store.go) | Validate reference formats and archive scope, then delegate byte operations |

[`filestore/module.go`](../module.go) registers both providers. The database
selects the backend through `storage.driver`. The same setting selects the
attachment blob store. The Artifact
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
readable. The S3 provider stages input and computes its digest before upload.
It publishes after successful object storage completion. Optional signed GET is
a separate capability used only after the caller authorizes the owning record.

## Contract tests

[`filestoretest.RunContractTests`](../filestoretest/contract.go) checks byte
counts, digests, random access, namespace isolation, repeated archive removal,
read failures, size limits, cancellation, and publication after close.
`TestLocalBackendContract` runs those cases against the filesystem provider.
`TestRegisteredBackendsRunContract` runs the same cases for every registered
factory using an in-process S3 endpoint. The opt-in live migration suite runs
the same contract against a real S3-compatible service.

## Add a provider

1. Implement `api.Backend` in a separate provider package.
2. Add a typed key to `api`, register the factory in `filestore/module.go`, and
   declare the package under the `filestore` seam in `server/architecture.json`.
3. Call `filestoretest.RunContractTests` from the provider package's tests.
   Run the registration test and archguard so the new factory is covered.
4. Update the provider table with the selection and any configuration.
