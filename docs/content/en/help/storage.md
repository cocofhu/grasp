---
title: Databases, file storage, and backups
navTitle: Storage and backups
description: Configure the database, S3 and deployment keys and restore a complete installation.
section: deploy
order: 12
keywords: [database, MySQL, PostgreSQL, DSN, S3, MinIO, backup, sandbox_backup, storage.s3, secrets_key, restore]
---

Grasp stores persistent files in **S3-compatible object storage**. The database holds permissions, queues, receipts, leases, versions and file references. Each controller can start with empty scratch space.

## Resuming chat output {#chat-stream}

All Servers require Redis, including single-node deployments. The startup script provides a private instance. Share the installation database and set the same `GRASP_REDIS_URL` on every replica. Encrypted GitHub and Codex device requests expire in Redis. If Redis loses this data, request a new code. Saved credentials remain in the installation database. The full and headless builds also use Redis for notifications and temporary chat output, including tool events, for 24 hours after the last write to a turn. Configure the Gateway’s `SBGW_REDIS_URL` separately.

After a Gateway change, the Server resumes from the last confirmed position on the original Worker and continues delivery over WebSocket. If Redis becomes unreachable or a fragment is missing, replay stops before the gap. Avoid resubmitting the prompt. Completed replies remain available in chat history.

You can close every chat tab while a reply is in progress. The message ID confirms that the Server accepted your request. The Server acknowledges delivery to the Worker only after the final reply commits. If the acknowledgement is lost, another Server can read the same receipt. The answer and usage are recorded once. A queue paused for review of an external action still needs the owner's decision.

After a network interruption, the Server reconnects to the original Worker if it is still running. If the Worker exits, the Runner restarts or the sandbox is replaced, saved answers remain available and the queue can advance. A lost computation without a complete result appears as interrupted. Recovery never resends a prompt or tool request.

If an external action has an unknown outcome, that chat pauses and retains its queued messages. Check the action using its call ID before choosing whether to continue or cancel those messages. Other chats can continue.

## Database {#database}

| Driver | When to use | Settings |
| --- | --- | --- |
| `mysql` | Existing MySQL service | `database.driver: mysql` and `database.dsn` / `GRASP_DB_DSN` |
| `postgres` | Docker and Kubernetes default, or external PostgreSQL | `database.driver: postgres` and `database.dsn` / `GRASP_DB_DSN` |

Docker and Kubernetes deploy PostgreSQL 16 with separate databases and users for Grasp and Gateway. Standalone binaries can use external databases. Set the driver and DSN for each service. Grasp creates its tables on first start.

```dotenv
# MySQL: Grasp passes the DSN as-is, so include charset and time parsing parameters
GRASP_DB_DRIVER=mysql
GRASP_DB_DSN='grasp:PASSWORD@tcp(db.example.com:3306)/grasp?charset=utf8mb4&parseTime=True&loc=Local'

# PostgreSQL: use verify-full in production to verify TLS certificates
GRASP_DB_DRIVER=postgres
GRASP_DB_DSN='postgresql://grasp:PASSWORD@db.example.com:5432/grasp?sslmode=verify-full&connect_timeout=10'
```

At startup, each Server takes a database lock, runs GORM `AutoMigrate` on the selected plugins’ models and seeds initial data. Grant the Server account permission to alter tables. Plan separate SQL for dropping or renaming columns and backfilling data.

The sandbox gateway supports **PostgreSQL only**. Set `SBGW_DB_DRIVER=postgres` and point `SBGW_DB_DSN` to a dedicated database per pool. Grasp Server and the gateway can use the same PostgreSQL instance but have different `sandboxes` schemas. Grant each account table and index creation and read/write access to its own database. All Gateways require `SBGW_REDIS_URL` for Runner routes. Kubernetes and E2B deployments also need a stable `SBGW_STATE_KEY` shared by the replicas in that pool.

## Credential encryption master key {#secrets-key}

Installation credentials (API keys, Git tokens, SSH keys) are encrypted in the database using a 32-byte random key supplied as Base64 via `security.secrets_key` or `GRASP_SECRETS_KEY`:

```bash
head -c 32 /dev/urandom | base64
```

- Supply the master key at startup. Stop writes before rotating it offline with `grasp rotate-secrets`.
- Mount the same read-only SSH private key at `GRASP_SANDBOX_SSH_KEY_PATH` on every controller. Set `GRASP_SSH_GATEWAY_HOST_KEY_PATH` to a separate stable host key when enabling the SSH gateway.
- Inject the key via a secret manager or environment variable, never commit it to Git, and store it alongside your database backups.

## Attachment and artifact files {#files}

Attachments, artifact bodies, file revisions, and conversation payloads are stored on disk while the database holds references.

| Setting | Default | Meaning |
| --- | --- | --- |
| `storage.max_file_bytes` / `GRASP_MAX_FILE_BYTES` | `134217728` (128 MiB) | Maximum size for a single agent file import; read at startup |

Use the same bucket and prefix on every controller in a deployment. When switching or restoring a database, check that the bucket and prefix point to its corresponding objects.

Within the installation prefix, `payloads/` contains messages, artifact revisions, workspace changes, forwarded inputs and Agent snapshots including Git history. `attachments/` holds uploads and cleanup intents, `backups/` holds sandbox archives and `usage/` holds pending reports.

Provide prefix listing, conditional creates, range reads, writes, multipart upload and delete access. Configure lifecycle cleanup for incomplete multipart uploads. Keep objects referenced by SQL out of expiration policies.

## Workspace archives in S3 {#workspace-archives}

![Animation: on stop the workspace becomes a gzip archive that skips dependency and cache folders, uploads to S3 in 8 MiB parts, the old restore point is pruned only after the new one verifies, and the latest archive is downloaded on restore.](/assets/help/video/s3backup-en.mp4)

Before stopping a Docker or Kubernetes sandbox, Grasp archives and verifies the workspace as gzip and only releases the container once verification succeeds; the next start restores the latest valid archive. Archives exclude regenerable directories (`node_modules`, `.venv`, `__pycache__`, `.cache`, and `.pnpm-store`). E2B uses native snapshots instead. See [Sandbox lifecycle](/en/help/sandbox-lifecycle/) for full details.

| Setting | Default | Meaning |
| --- | --- | --- |
| `sandbox_backup.max_bytes` / `GRASP_SANDBOX_BACKUP_MAX_BYTES` | `4294967296` (4 GiB) | Size limit per compressed archive; oversized workspaces refuse to stop |
| `sandbox_backup.keep` / `GRASP_SANDBOX_BACKUP_KEEP` | `1` | Successful restore points kept per sandbox (shared with E2B snapshots); older points are pruned only after a new save succeeds |

### Configure S3 {#s3}

Single-node and cluster deployments both require an existing S3-compatible bucket. For a local demo, `./start.sh` can provision MinIO in a separate container.

| YAML | Environment variable | Default | Meaning |
| --- | --- | --- | --- |
| `storage.s3.bucket` | `GRASP_STORAGE_S3_BUCKET` | Required | Bucket for all persistent files |
| `storage.s3.region` | `GRASP_STORAGE_S3_REGION` | `us-east-1` | Region |
| `storage.s3.endpoint` | `GRASP_STORAGE_S3_ENDPOINT` | empty | Compatible service endpoint (such as `https://minio.example.com:9000`); blank uses the AWS endpoint for the region |
| `storage.s3.prefix` | `GRASP_STORAGE_S3_PREFIX` | empty | Relative object key prefix (for example `prod/conversation`) |
| `storage.s3.access_key_id` | `GRASP_STORAGE_S3_ACCESS_KEY_ID` | empty | Access key ID |
| `storage.s3.secret_access_key` | `GRASP_STORAGE_S3_SECRET_ACCESS_KEY` | empty | Secret access key |
| `storage.s3.path_style` | `GRASP_STORAGE_S3_PATH_STYLE` | `false` | Path-style bucket addressing; typically required for MinIO and self-hosted object stores |

AWS S3 example:

```yaml
sandbox_backup:
  keep: 1
storage:
  s3:
    bucket: grasp-backups
    region: ap-northeast-1
    prefix: prod/conversation
```

MinIO example with environment credentials:

```dotenv
GRASP_STORAGE_S3_BUCKET=grasp-backups
GRASP_STORAGE_S3_ENDPOINT=https://minio.example.com:9000
GRASP_STORAGE_S3_PATH_STYLE=true
GRASP_STORAGE_S3_ACCESS_KEY_ID=grasp
GRASP_STORAGE_S3_SECRET_ACCESS_KEY=CHANGE_ME
```

Pre-create the bucket. Grant `s3:PutObject`, `s3:GetObject`, `s3:DeleteObject` and `s3:AbortMultipartUpload` on objects in the deployment prefix. Grant `s3:ListBucket` on the bucket with an `s3:prefix` condition for that prefix. Archives use 8 MiB parts. The `keep` setting controls sandbox restore points only. Avoid blanket expiry rules on live application objects.

Restart Grasp after changing the configuration. Choose an idle test project and stop its Docker or Kubernetes sandbox. Verify a new object under `prefix/`. After restoring, check files, branches and uncommitted changes in the primary workspace and all other workspaces. One archive covers all workspaces in that sandbox. Keep it intact when backing up and restoring. For access errors, check endpoint, region, `path_style` and credentials.

## Backup and restore {#backup}

| Back up | Location |
| --- | --- |
| Grasp database | PostgreSQL database `grasp` or the configured external database |
| S3 | Entire `<prefix>/`, including pending cleanup and usage events |
| Secrets | `GRASP_SECRETS_KEY`, sandbox SSH key and optional SSH gateway host key |
| Gateway database | `grasp_gateway` in the Docker example. Back up `SBGW_STATE_KEY` separately for encrypted deployments. |
| Deployment configuration | Grasp and gateway YAML files and `.env` |

Pause writes and capture the databases, object versions and Gateway state at the same recovery point. Keep a separate record of subsequent access changes and project deletions, including project IDs, times and affected accounts. Keep those records outside the rollback scope.

1. Isolate user traffic and stop the old controllers. Restore the databases and objects to the same point in time. Check the inventory under the target prefix. Overwriting objects in place can leave newer objects behind.
2. An older backup can restore revoked access and deleted projects. Reconcile the intended state against the independent records. Use normal management actions to reapply necessary revocations and deletions. Check project IDs and the impact summary before deleting. Keep the installation isolated if you cannot verify the intended state.
3. Restart the service. Verify that former members no longer have access and deleted projects remain absent. Check message history, downloads, Agent revisions and workspace recovery before admitting user traffic.

Start with an empty database and a fresh S3 namespace. This release provides no import from an older deployment.
