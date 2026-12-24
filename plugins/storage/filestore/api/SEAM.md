# File payload storage

## Capability

Store immutable payload bytes by SHA-256 digest in a shared namespace or a
workspace archive. Readers support byte ranges. The `platform` module owns the
`filestore` seam in `architecture.json`.

## Roles

| Role | Package or file | Responsibility |
| --- | --- | --- |
| Definition | [`filestore/api`](backend.go) | Backend, object key and the closed-store error |
| Provider | [`filestore/s3`](../s3/store.go) | Scoped S3 objects, bounded staging and archive deletion |
| Consumer | [`filestore`](../store.go) | Validate reference formats and archive scope, then delegate byte operations |

[`filestore/module.go`](../module.go) receives the installation’s payload bucket directly. Storage scopes attachments and sandbox backups separately. The Artifact
module opens authorized payloads for HTTP, MCP and ZIP, and Workspace Changes
uses the archive namespace for baselines and cleanup. GORM serializers retain
their existing names and reference encoding.

A provider receives canonical workspace archive IDs and lowercase hex digests
from `filestore`. An empty archive ID means the shared namespace. `Put` resolves
the write's archive once the payload is ready to publish and returns the archive
ID, digest, and byte count after publication. The provider computes the digest before publishing to S3. A zero
limit leaves the input unbounded. `Close` fences new archive mutations and
prevents in-flight writes from publishing afterward. Committed payloads remain
readable.

## Contract tests

[`filestoretest.RunContractTests`](../filestoretest/contract.go) checks byte
counts, digests, random access, namespace isolation, repeated archive removal,
read failures, size limits, cancellation, and publication after close.
`TestS3BackendContract` exercises the backend with isolated buckets. Run
`python3 scripts/check-object-store.py` to exercise the SDK, S3 multipart
uploads, range reads, cross-controller access and cleanup through HTTP.
