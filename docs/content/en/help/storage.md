---
title: Databases, file storage, and backups
navTitle: Storage and backups
description: Choose SQLite, MySQL, or PostgreSQL, configure local or S3-compatible attachment storage and workspace backups, and plan consistent backup and restore procedures.
section: deploy
order: 12
keywords: [database, SQLite, MySQL, PostgreSQL, DSN, S3, MinIO, backup, solo_backup, blobs_root, secrets_key, restore]
---

Grasp stores persistent data in four places: the **database**, **attachment and artifact files**, **sandbox workspace archives**, and the **credential encryption master key**. Keep all four on persistent volumes or managed services and back them up as a unit. The sandbox gateway maintains its own separate database for sandbox state and creation specs.

## Database {#database}

| Driver | When to use | Settings |
| --- | --- | --- |
| `sqlite` (default) | Single-instance deployments and local evaluation | `database.path` / `GRASP_DB`, default `grasp.db`; containers typically mount `/data/grasp.db` on a persistent volume |
| `mysql` | Existing MySQL service | `database.driver: mysql` and `database.dsn` / `GRASP_DB_DSN` |
| `postgres` | Existing PostgreSQL service | `database.driver: postgres` and `database.dsn` / `GRASP_DB_DSN` |

When no driver is explicitly specified, a DSN beginning with `postgresql://` selects `postgres`, while any other non-empty DSN selects `mysql`. Tables are created automatically on first start.

```dotenv
# MySQL: Grasp passes the DSN as-is, so include charset and time parsing parameters
GRASP_DB_DRIVER=mysql
GRASP_DB_DSN='grasp:PASSWORD@tcp(db.example.com:3306)/grasp?charset=utf8mb4&parseTime=True&loc=Local'

# PostgreSQL: use verify-full in production to verify TLS certificates
GRASP_DB_DRIVER=postgres
GRASP_DB_DSN='postgresql://grasp:PASSWORD@db.example.com:5432/grasp?sslmode=verify-full&connect_timeout=10'
```

Configure the gateway database independently (`SBGW_DB_DRIVER`, `SBGW_DB_DSN`). Because Grasp and the gateway define different `sandboxes` table schemas, give each service its own database when sharing one server instance, and grant each account privileges to create tables and indexes and read/write its own schema. A MySQL gateway also supports split `database.host`, `port`, `user`, `password`, and `name` fields, appending `charset=utf8mb4&parseTime=True&loc=Local` when parameters are omitted.

## Credential encryption master key {#secrets-key}

Workspace credentials (API keys, Git tokens, SSH keys) are encrypted in the database using a 32-byte random key supplied as Base64 via `security.secrets_key` or `GRASP_SECRETS_KEY`:

```bash
head -c 32 /dev/urandom | base64
```

- **Do not rotate**: changing the master key renders previously encrypted credentials unreadable.
- **Set explicitly in production**: Grasp auto-generates `secrets.key` next to the database only in non-`production` mode with SQLite. With MySQL, PostgreSQL, or `production` mode, nothing is generated and saving credentials fails until a key is provided. `./start.sh` generates one into `.env`.
- Inject the key via a secret manager or environment variable, never commit it to Git, and store it alongside your database backups.

## Attachment and artifact files {#files}

Attachments, artifact bodies, file revisions, and conversation payloads live on a local volume or in an S3-compatible bucket. The database holds references.

| Setting | Default | Meaning |
| --- | --- | --- |
| `storage.blobs_root` / `GRASP_BLOBS_ROOT` | `data/blobs` | Root storage directory; artifact and message payloads live under `payloads/sha256/` |
| `storage.max_file_bytes` / `GRASP_MAX_FILE_BYTES` | `134217728` (128 MiB) | Maximum size for a single agent file import; read at startup |
| `storage.driver` / `GRASP_STORAGE_DRIVER` | `local` | Select the local filesystem or `s3` |

Local storage needs a persistent volume supporting atomic rename and `fsync`. Replicas that share a database also share this volume. S3 replicas use the same private bucket prefix and keep a local volume for the remaining application data.

### S3 for attachments and artifacts {#file-s3}

Create a private bucket. Set `storage.s3.bucket`, `region`, `endpoint`, `prefix`, and `path_style` using YAML or the corresponding `GRASP_STORAGE_S3_*` environment variables. Leave `endpoint` blank for AWS. MinIO usually needs path-style addressing. For Tencent Cloud COS, use the full bucket name with its APPID, the bucket region, and `https://cos.<region>.myqcloud.com` with virtual-host addressing. Inject `GRASP_STORAGE_S3_ACCESS_KEY_ID` and `GRASP_STORAGE_S3_SECRET_ACCESS_KEY` through secrets. Grant `s3:ListBucket` on the bucket and `s3:GetObject`, `s3:PutObject`, `s3:DeleteObject`, and `s3:AbortMultipartUpload` on the prefix.

Pause all writers and take a matching database and local file backup. Run `grasp-server storage-migrate /path/to/config.yaml` with the original configuration and mounted data. Rerun the same command to resume. It verifies the SHA-256 of previously copied objects. Set `storage.driver: s3` after the command succeeds. Use `--initialize-empty` for a fresh deployment. To switch back after writing to S3, pause writers and run `grasp-server storage-migrate --to-local /path/to/config.yaml` before selecting the local driver. Both copies are retained.

If you enable `storage.s3.signed_downloads`, authorized downloads can redirect to a signed URL that expires after five minutes by default. Set `public_endpoint` to a separate HTTPS origin reachable by browsers and adjust the lifetime with `signed_url_ttl`. Grasp continues serving inline HTML, SVG, PDF, and text previews. Enable the separate `sandbox_direct` setting when sandboxes can reach the object store.

## Workspace archives: local directory or S3 {#workspace-archives}

![Animation: on stop the workspace becomes a gzip archive that skips dependency and cache folders, uploads to S3 in 8 MiB parts, the old restore point is pruned only after the new one verifies, and the latest archive is downloaded on restore.](/assets/help/video/s3backup-en.mp4)

Before stopping a Docker or Kubernetes sandbox, Grasp archives and verifies the workspace as gzip and only releases the container once verification succeeds; the next start restores the latest valid archive. Archives exclude regenerable directories (`node_modules`, `.venv`, `__pycache__`, `.cache`, and `.pnpm-store`). E2B uses native snapshots instead. See [Sandbox lifecycle](/en/help/sandbox-lifecycle/) for full details.

| Setting | Default | Meaning |
| --- | --- | --- |
| `solo_backup.local_dir` / `GRASP_SOLO_BACKUP_DIR` | `data/solo-backups` | Local archive directory when S3 is not configured |
| `solo_backup.max_bytes` / `GRASP_SOLO_BACKUP_MAX_BYTES` | `4294967296` (4 GiB) | Size limit per compressed archive; oversized workspaces refuse to stop |
| `solo_backup.keep` / `GRASP_SOLO_BACKUP_KEEP` | `1` | Successful restore points kept per sandbox (shared with E2B snapshots); older points are pruned only after a new save succeeds |

### Configure S3 {#s3}

Setting `solo_backup.s3.bucket` switches workspace archives to S3; leaving it unset uses the local directory. AWS S3 and S3-compatible services such as MinIO, Ceph RGW, and cloud S3 endpoints are supported.

| YAML | Environment variable | Default | Meaning |
| --- | --- | --- | --- |
| `solo_backup.s3.bucket` | `GRASP_SOLO_BACKUP_S3_BUCKET` | empty | Bucket name; enables S3 when set |
| `solo_backup.s3.region` | `GRASP_SOLO_BACKUP_S3_REGION` | `us-east-1` | Region |
| `solo_backup.s3.endpoint` | `GRASP_SOLO_BACKUP_S3_ENDPOINT` | empty | Compatible service endpoint (such as `https://minio.example.com:9000`); blank uses the AWS endpoint for the region |
| `solo_backup.s3.prefix` | `GRASP_SOLO_BACKUP_S3_PREFIX` | empty | Relative object key prefix (for example `prod/solo`) |
| `solo_backup.s3.access_key_id` | `GRASP_SOLO_BACKUP_S3_ACCESS_KEY_ID` | empty | Access key ID |
| `solo_backup.s3.secret_access_key` | `GRASP_SOLO_BACKUP_S3_SECRET_ACCESS_KEY` | empty | Secret access key |
| `solo_backup.s3.path_style` | `GRASP_SOLO_BACKUP_S3_PATH_STYLE` | `false` | Path-style bucket addressing; typically required for MinIO and self-hosted object stores |

AWS S3 example:

```yaml
solo_backup:
  keep: 1
  s3:
    bucket: grasp-backups
    region: ap-northeast-1
    prefix: prod/solo
```

MinIO example with environment credentials:

```dotenv
GRASP_SOLO_BACKUP_S3_BUCKET=grasp-backups
GRASP_SOLO_BACKUP_S3_ENDPOINT=https://minio.example.com:9000
GRASP_SOLO_BACKUP_S3_PATH_STYLE=true
GRASP_SOLO_BACKUP_S3_ACCESS_KEY_ID=grasp
GRASP_SOLO_BACKUP_S3_SECRET_ACCESS_KEY=CHANGE_ME
```

Grant the key minimum IAM permissions on `bucket/prefix/*`: `s3:PutObject`, `s3:GetObject`, `s3:DeleteObject`, and `s3:AbortMultipartUpload`. Grasp uploads in `8 MiB` parts and never lists the bucket. Provision the bucket beforehand; manage bucket versioning or lifecycle rules in your object store while Grasp prunes its own older restore points according to `keep`.

Restart Grasp after saving configuration. To verify, stop a Solo session on Docker or Kubernetes, confirm a new object appears under `prefix/`, then restore the session and verify workspace files are intact. Access-denied errors usually point to endpoint, region, `path_style`, or credential mismatches.

## Backup and restore {#backup}

| Back up | Location |
| --- | --- |
| Grasp database | SQLite file, or MySQL / PostgreSQL database |
| Attachment and artifact files | Entire `storage.blobs_root` directory, or the configured S3 prefix and object versions |
| Workspace archives | `solo_backup.local_dir`, or the S3 bucket |
| Credential encryption master key | `GRASP_SECRETS_KEY`, plus the auto-generated `secrets.key` in non-`production` mode |
| Agent profiles | `engine.profiles_root` (default `data/profiles`) |
| Gateway database | `gateway.db` in the Docker example |
| Deployment configuration | Grasp and gateway YAML files and `.env` |

Pause writes and snapshot the database and file directory or bucket prefix together. Enable bucket versioning and retain objects and versions still referenced by the database or a backup. For online backups, snapshot the database first, then copy the file directory while retaining every file referenced during the window. Always restore the database and file directory from the same backup set; images rendering as `blob:` or returning `404` indicate mismatched backup timestamps. See [Quick start](/en/guide/quick-start/#backup) for the release stack's directory layout.

After an upgrade, older inline payloads migrate to file references in the background. To verify completion manually, run `go run ./cmd/migrate-files -config /path/to/config.yaml` inside `server/`; migration is complete only when the summary reports zero failures and `deferred=0`. Older server versions cannot read a migrated database, so rollbacks must restore both the pre-upgrade database and file directory together.
