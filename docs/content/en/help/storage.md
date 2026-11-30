---
title: Databases, file storage, and backups
navTitle: Storage and backups
description: Choose SQLite, MySQL, or PostgreSQL, configure attachment storage and S3 workspace backups, and plan consistent backup and restore.
section: deploy
order: 12
keywords: [database, SQLite, MySQL, PostgreSQL, DSN, S3, MinIO, backup, solo_backup, blobs_root, secrets_key, restore]
---

Grasp keeps four kinds of persistent data: the **database**, **attachment and artifact files**, **sandbox workspace archives**, and the **credential encryption master key**. Keep all four on persistent volumes or external services and back them up together. The gateway has its own database for sandbox records and creation specs.

## Database {#database}

| Driver | When to use | Settings |
| --- | --- | --- |
| `sqlite` (default) | Single-instance deployments and local demos | `database.path` / `GRASP_DB`, default `grasp.db`. Containers usually use `/data/grasp.db` on a persistent volume |
| `mysql` | An existing MySQL service | `database.driver: mysql` and `database.dsn` / `GRASP_DB_DSN` |
| `postgres` | An existing PostgreSQL service | `database.driver: postgres` and `database.dsn` / `GRASP_DB_DSN` |

Without an explicit driver, a DSN starting with `postgresql://` selects `postgres` and any other non-empty DSN selects `mysql`. Tables are created on first start.

```dotenv
# MySQL: Grasp uses the DSN as given, so include charset and time parsing
GRASP_DB_DRIVER=mysql
GRASP_DB_DSN='grasp:PASSWORD@tcp(db.example.com:3306)/grasp?charset=utf8mb4&parseTime=True&loc=Local'

# PostgreSQL: verify certificates in production
GRASP_DB_DRIVER=postgres
GRASP_DB_DSN='postgresql://grasp:PASSWORD@db.example.com:5432/grasp?sslmode=verify-full&connect_timeout=10'
```

Configure the gateway database separately (`SBGW_DB_DRIVER`, `SBGW_DB_DSN`). The two `sandboxes` tables differ, so give each service its own database when they share an instance, and grant each account the rights to create tables and indexes and to read and write its own database. A MySQL gateway can also use the split `database.host`, `port`, `user`, `password`, and `name` fields; missing parameters default to `charset=utf8mb4&parseTime=True&loc=Local`.

## Credential encryption master key {#secrets-key}

Workspace credentials (API keys, Git tokens and so on) are encrypted in the database. The master key comes from `security.secrets_key` or `GRASP_SECRETS_KEY` and is 32 random bytes in base64:

```bash
head -c 32 /dev/urandom | base64
```

- **Never rotate it.** A different key cannot decrypt credentials saved earlier.
- **Set it explicitly in production.** Grasp generates `secrets.key` next to the database only in non-production mode with a SQLite file. With MySQL, PostgreSQL, or production mode nothing is generated and credentials cannot be saved until a key is set. `./start.sh` generates one into `.env`.
- Inject it through a secret or environment variable, never commit it, and keep it in the same backup set as the database.

## Attachment and artifact files {#files}

Attachments, artifact bodies, revisions, and conversation payloads are stored as files; the database keeps only references.

| Setting | Default | Meaning |
| --- | --- | --- |
| `storage.blobs_root` / `GRASP_BLOBS_ROOT` | `data/blobs` | File root; artifact and message payloads live under `payloads/sha256/` |
| `storage.max_file_bytes` / `GRASP_MAX_FILE_BYTES` | 134217728 (128 MiB) | Limit for one agent file import, applied at start |
| `storage.driver` / `GRASP_STORAGE_DRIVER` | `local` | Only the local file system is implemented |

Put the whole directory on a persistent volume. Grasp instances that share a database must mount the **same** directory on a file system that supports atomic rename and fsync; container scratch space or per-instance disks will not work. Attachments do not support object storage yet; S3 is only used for the workspace archives below.

## Workspace archives: local directory or S3 {#workspace-archives}

![Animation: on stop the workspace becomes a gzip archive that skips dependency and cache folders, uploads to S3 in 8 MiB parts, the old restore point is pruned only after the new one verifies, and the latest archive is downloaded on restore.](/assets/help/video/s3backup-en.mp4)

Before a Docker or Kubernetes sandbox stops, Grasp archives and verifies the workspace as gzip, and only then releases the container; the next use restores the latest good archive. Archives skip rebuildable folders such as `node_modules`, `.venv`, `__pycache__`, `.cache`, and `.pnpm-store`. E2B uses native snapshots instead. See [Sandbox lifecycle](/en/help/sandbox-lifecycle/) for the full behavior.

| Setting | Default | Meaning |
| --- | --- | --- |
| `solo_backup.local_dir` / `GRASP_SOLO_BACKUP_DIR` | `data/solo-backups` | Local directory when S3 is not configured |
| `solo_backup.max_bytes` / `GRASP_SOLO_BACKUP_MAX_BYTES` | 4294967296 (4 GiB) | Limit for one compressed archive; larger workspaces cannot stop |
| `solo_backup.keep` / `GRASP_SOLO_BACKUP_KEEP` | `1` | Good restore points kept per sandbox, shared with E2B snapshots. Older points are removed only after a new save succeeds |

### Configure S3 {#s3}

Setting `solo_backup.s3.bucket` switches archives to S3; otherwise the local directory is used. AWS S3 and S3-compatible services such as MinIO, Ceph RGW, and cloud providers' S3-compatible endpoints are supported.

| YAML | Environment variable | Default | Meaning |
| --- | --- | --- | --- |
| `solo_backup.s3.bucket` | `GRASP_SOLO_BACKUP_S3_BUCKET` | empty | Bucket name; setting it enables S3 |
| `solo_backup.s3.region` | `GRASP_SOLO_BACKUP_S3_REGION` | `us-east-1` | Region |
| `solo_backup.s3.endpoint` | `GRASP_SOLO_BACKUP_S3_ENDPOINT` | empty | Endpoint of a compatible service, such as `https://minio.example.com:9000`; empty uses the AWS endpoint for the region |
| `solo_backup.s3.prefix` | `GRASP_SOLO_BACKUP_S3_PREFIX` | empty | Object key prefix; must be relative, for example `prod/solo` |
| `solo_backup.s3.access_key_id` | `GRASP_SOLO_BACKUP_S3_ACCESS_KEY_ID` | empty | Access key ID |
| `solo_backup.s3.secret_access_key` | `GRASP_SOLO_BACKUP_S3_SECRET_ACCESS_KEY` | empty | Secret access key |
| `solo_backup.s3.path_style` | `GRASP_SOLO_BACKUP_S3_PATH_STYLE` | `false` | Path-style addressing, usually required by MinIO and other self-hosted servers |

AWS S3:

```yaml
solo_backup:
  keep: 1
  s3:
    bucket: grasp-backups
    region: ap-northeast-1
    prefix: prod/solo
```

MinIO, with credentials from the environment:

```dotenv
GRASP_SOLO_BACKUP_S3_BUCKET=grasp-backups
GRASP_SOLO_BACKUP_S3_ENDPOINT=https://minio.example.com:9000
GRASP_SOLO_BACKUP_S3_PATH_STYLE=true
GRASP_SOLO_BACKUP_S3_ACCESS_KEY_ID=grasp
GRASP_SOLO_BACKUP_S3_SECRET_ACCESS_KEY=CHANGE_ME
```

Grant the key the minimum on `bucket/prefix/*`: `s3:PutObject`, `s3:GetObject`, `s3:DeleteObject`, and `s3:AbortMultipartUpload`. Grasp uploads in 8 MiB parts and never lists the bucket. Create the bucket in advance; configure versioning or lifecycle rules on the storage service if you need them. Grasp only deletes its own older restore points according to `keep`.

Restart Grasp after changing these settings. To verify, stop a Solo session on Docker or Kubernetes, check that a new object appears under `prefix/`, then restore the session and confirm the files are back. Authentication failures show as access denied; check the endpoint, region, path-style setting, and keys first.

## Backup and restore {#backup}

| Back up | Location |
| --- | --- |
| Grasp database | SQLite file, or the MySQL / PostgreSQL database |
| Attachment and artifact files | The whole `storage.blobs_root` directory |
| Workspace archives | `solo_backup.local_dir`, or the S3 bucket |
| Credential encryption master key | `GRASP_SECRETS_KEY`, plus the generated `secrets.key` in non-production mode |
| Agent profiles | `engine.profiles_root`, default `data/profiles` |
| Gateway database | `gateway.db` in the Docker example |
| Deployment configuration | Grasp and gateway YAML, `.env` |

The simplest approach is to stop writes and back up the database and file directory together. For online backups, snapshot the database first, then copy the file directory, keeping every file referenced during the backup. Restore the database and files from the same backup; images showing `blob:` or 404 usually mean they do not match. For the release stack's directories, see [Quick start](/en/guide/quick-start/#backup).

After an upgrade, older data moves to file references in the background. To confirm, run `go run ./cmd/migrate-files -config /path/to/config.yaml` in `server/`; it is complete only when the report shows no failures and `deferred=0`. A migrated database cannot be read by an older version, so a rollback must restore the pre-upgrade database and file directory together.
