---
title: Databases, file storage, and backups
navTitle: Storage and backups
description: Choose SQLite, MySQL, or PostgreSQL, configure attachment storage and S3 workspace backups, and plan consistent backup and restore procedures.
section: deploy
order: 12
keywords: [database, SQLite, MySQL, PostgreSQL, DSN, S3, MinIO, backup, sandbox_backup, blobs_root, secrets_key, restore]
---

Grasp stores persistent data in four places: the **database**, **attachment and artifact files**, **sandbox workspace archives**, and the **credential encryption master key**. Keep all four on persistent volumes or managed services and back them up as a unit. The sandbox gateway maintains its own separate database for sandbox state and creation specs.

## Database {#database}

| Driver | When to use | Settings |
| --- | --- | --- |
| `sqlite` (default) | Single-instance deployments and local evaluation | `database.path` / `GRASP_DB`, default `grasp.db`; containers typically mount `/data/grasp.db` on a persistent volume |
| `mysql` | Existing MySQL service | `database.driver: mysql` and `database.dsn` / `GRASP_DB_DSN` |
| `postgres` | Existing PostgreSQL service | `database.driver: postgres` and `database.dsn` / `GRASP_DB_DSN` |

SQLite is the default and requires an empty DSN. Network databases require both the driver and DSN. Compose mounts the SQLite file path for use only in SQLite mode. Grasp creates the tables on first start. Choose one of the following configurations.

```dotenv
# MySQL: Grasp passes the DSN as-is, so include charset and time parsing parameters
GRASP_DB_DRIVER=mysql
GRASP_DB_DSN='grasp:PASSWORD@tcp(db.example.com:3306)/grasp?charset=utf8mb4&parseTime=True&loc=Local'

# PostgreSQL: use verify-full in production to verify TLS certificates
GRASP_DB_DRIVER=postgres
GRASP_DB_DSN='postgresql://grasp:PASSWORD@db.example.com:5432/grasp?sslmode=verify-full&connect_timeout=10'
```

Configure the gateway database independently (`SBGW_DB_DRIVER`, `SBGW_DB_DSN`). Because Grasp and the gateway define different `sandboxes` table schemas, give each service its own database when sharing one server instance, and grant each account privileges to create tables and indexes and read/write its own schema. For a MySQL gateway, choose either a DSN or separate connection fields. The separate fields require `database.host`, `user`, and `name`, with optional `port` and `password`. The gateway adds `charset=utf8mb4&parseTime=True&loc=Local` when `params` is omitted.

## Credential encryption master key {#secrets-key}

Installation credentials (API keys, Git tokens, SSH keys) are encrypted in the database using a 32-byte random key supplied as Base64 via `security.secrets_key` or `GRASP_SECRETS_KEY`:

```bash
head -c 32 /dev/urandom | base64
```

- **Do not rotate**: changing the master key renders previously encrypted credentials unreadable.
- **Set explicitly in production**: Grasp auto-generates `secrets.key` next to the database only in non-`production` mode with SQLite. With MySQL, PostgreSQL, or `production` mode, nothing is generated and saving credentials fails until a key is provided. `./start.sh` generates one into `.env`.
- Inject the key via a secret manager or environment variable, never commit it to Git, and store it alongside your database backups.

## Attachment and artifact files {#files}

Attachments, artifact bodies, file revisions, and conversation payloads are stored on disk while the database holds references.

| Setting | Default | Meaning |
| --- | --- | --- |
| `storage.blobs_root` / `GRASP_BLOBS_ROOT` | `data/blobs` | Root storage directory; artifact and message payloads live under `payloads/sha256/` |
| `storage.max_file_bytes` / `GRASP_MAX_FILE_BYTES` | `134217728` (128 MiB) | Maximum size for a single agent file import; read at startup |

Mount this entire directory on a persistent volume. Multiple Grasp replicas sharing one database must mount the **same** shared directory backed by a filesystem supporting atomic rename and `fsync`; ephemeral container storage or per-instance disks will corrupt references.

With S3 enabled, attachment bodies and `meta.json` live under `<prefix>/<tenant>/attachments/`. Workspace archives live under `<prefix>/<tenant>/backups/`. The tenant is the installation ID. Omit `<prefix>/` when no prefix is configured. Artifact versions, message payloads, profiles and journals still require a shared persistent volume.

**Migrate existing data before switching storage.** Changing the storage backend, bucket or prefix changes where Grasp reads files immediately. Grasp does not move existing objects or fall back to the old location. Pause writes and take a backup. Copy attachment bodies, metadata and any archives you need to keep, preserving the installation ID and relative paths. Verify object counts and contents before switching all nodes. Keep the original data until you have opened historical attachment links and verified an existing restore point.

## Workspace archives: local directory or S3 {#workspace-archives}

![Animation: on stop the workspace becomes a gzip archive that skips dependency and cache folders, uploads to S3 in 8 MiB parts, the old restore point is pruned only after the new one verifies, and the latest archive is downloaded on restore.](/assets/help/video/s3backup-en.mp4)

Before stopping a Docker or Kubernetes sandbox, Grasp archives and verifies the workspace as gzip and only releases the container once verification succeeds; the next start restores the latest valid archive. Archives exclude regenerable directories (`node_modules`, `.venv`, `__pycache__`, `.cache`, and `.pnpm-store`). E2B uses native snapshots instead. See [Sandbox lifecycle](/en/help/sandbox-lifecycle/) for full details.

| Setting | Default | Meaning |
| --- | --- | --- |
| `sandbox_backup.local_dir` / `GRASP_SANDBOX_BACKUP_DIR` | `data/sandbox-backups` | Local archive directory when S3 is not configured |
| `sandbox_backup.max_bytes` / `GRASP_SANDBOX_BACKUP_MAX_BYTES` | `4294967296` (4 GiB) | Size limit per compressed archive; oversized workspaces refuse to stop |
| `sandbox_backup.keep` / `GRASP_SANDBOX_BACKUP_KEEP` | `1` | Successful restore points kept per sandbox (shared with E2B snapshots); older points are pruned only after a new save succeeds |

### Configure S3 {#s3}

Setting `storage.s3.bucket` enables S3 for attachments and workspace archives. Objects are separated by installation and kind. An empty bucket setting uses local directories. AWS S3 and S3-compatible services such as MinIO, Ceph RGW, and cloud S3 endpoints are supported.

| YAML | Environment variable | Default | Meaning |
| --- | --- | --- | --- |
| `storage.s3.bucket` | `GRASP_STORAGE_S3_BUCKET` | empty | Bucket name; enables S3 when set |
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

Grant the key minimum IAM permissions on `bucket/prefix/*`: `s3:PutObject`, `s3:GetObject`, `s3:DeleteObject`, and `s3:AbortMultipartUpload`. Grasp uploads in `8 MiB` parts and never lists the bucket. Provision the bucket beforehand; manage bucket versioning or lifecycle rules in your object store while Grasp prunes its own older restore points according to `keep`.

Restart Grasp after changing the configuration. Choose an idle test project and stop its Docker or Kubernetes sandbox. Verify a new object under `prefix/`. After restoring, check files, branches and uncommitted changes in the primary workspace and all other workspaces. One archive covers all workspaces in that sandbox. Keep it intact when backing up and restoring. For access errors, check endpoint, region, `path_style` and credentials.

## Backup and restore {#backup}

| Back up | Location |
| --- | --- |
| Grasp database | SQLite file, or MySQL / PostgreSQL database |
| Local files | Always back up the complete `storage.blobs_root` directory, including message and artifact payloads and, in local mode, `attachments/<tenant>/` |
| S3 attachments | When S3 is enabled, back up bodies and metadata under `<prefix>/<tenant>/attachments/` |
| Workspace archives | Local `sandbox_backup.local_dir` or `<prefix>/<tenant>/backups/` in S3 |
| Credential encryption master key | `GRASP_SECRETS_KEY`, plus the auto-generated `secrets.key` in non-`production` mode |
| Agent profiles | `engine.profiles_root` (default `data/profiles`) |
| Gateway database | `gateway.db` in the Docker example |
| Deployment configuration | Grasp and gateway YAML files and `.env` |

The safest backup procedure pauses writes and snapshots the database and file directory together. For online backups, snapshot the database first, then copy the file directory while retaining every file referenced during the window. Always restore the database and file directory from the same backup set; images rendering as `blob:` or returning `404` indicate mismatched backup timestamps. See [Quick start](/en/guide/quick-start/#backup) for the release stack's directory layout.

This release cannot reuse the previous database. Start with separate empty databases for Grasp and the gateway, fresh storage volumes and dedicated sandbox resources. Existing chats, workflows and artifacts remain with the previous installation. To roll back, use that version with its database, files and keys from the same backup set.
