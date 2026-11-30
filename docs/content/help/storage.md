---
title: 数据库、文件存储与备份
navTitle: 存储与备份
description: 选择 SQLite、MySQL 或 PostgreSQL，配置附件目录和 S3 工作区备份，规划一致的备份与恢复。
section: deploy
order: 12
keywords: [数据库, SQLite, MySQL, PostgreSQL, DSN, S3, MinIO, COS, OSS, 备份, solo_backup, blobs_root, secrets_key, 恢复]
---

Grasp 的持久数据分成四类：**数据库**、**附件与产物文件**、**沙箱工作区归档**和**凭据加密主密钥**。四者要放在持久卷或外部服务上，并且一起备份。网关另有自己的数据库，记录沙箱和创建规格。

## 数据库 {#database}

| 驱动 | 适用场景 | 配置 |
| --- | --- | --- |
| `sqlite`，默认 | 单实例部署、本地演示 | `database.path` / `GRASP_DB`，默认 `grasp.db`。容器里通常设为 `/data/grasp.db` 并挂持久卷 |
| `mysql` | 已有 MySQL 服务 | `database.driver: mysql`，`database.dsn` / `GRASP_DB_DSN` |
| `postgres` | 已有 PostgreSQL 服务 | `database.driver: postgres`，`database.dsn` / `GRASP_DB_DSN` |

未写驱动时，`postgresql://` 开头的 DSN 推导为 `postgres`，其他非空 DSN 推导为 `mysql`。首次启动时自动建表。

```dotenv
# MySQL：Grasp 按原样使用 DSN，请写上字符集和时间解析参数
GRASP_DB_DRIVER=mysql
GRASP_DB_DSN='grasp:PASSWORD@tcp(db.example.com:3306)/grasp?charset=utf8mb4&parseTime=True&loc=Local'

# PostgreSQL：生产环境用 verify-full 校验证书
GRASP_DB_DRIVER=postgres
GRASP_DB_DSN='postgresql://grasp:PASSWORD@db.example.com:5432/grasp?sslmode=verify-full&connect_timeout=10'
```

网关的数据库单独配置（`SBGW_DB_DRIVER`、`SBGW_DB_DSN`）。两端的 `sandboxes` 表结构不同，共用一个数据库实例时为它们各建一个库，并给各自账号授予建表、建索引和读写本库的权限。MySQL 网关也可用 `database.host`、`port`、`user`、`password`、`name` 分项配置，未写参数时自动补 `charset=utf8mb4&parseTime=True&loc=Local`。

## 凭据加密主密钥 {#secrets-key}

工作区凭据（API Key、Git Token 等）在数据库里加密保存，主密钥来自 `security.secrets_key` 或 `GRASP_SECRETS_KEY`，是 base64 编码的 32 字节随机值：

```bash
head -c 32 /dev/urandom | base64
```

- **不要轮换。** 换了密钥，已保存的凭据就无法解密。
- **生产环境必须显式配置。** 只有非 production 模式且使用 SQLite 文件时，Grasp 才会在数据库旁自动生成 `secrets.key`；使用 MySQL、PostgreSQL 或 production 模式时不自动生成，未配置就无法保存凭据。`./start.sh` 会生成一个并写入 `.env`。
- 密钥通过 Secret 或环境变量注入，不要提交到仓库，并和数据库放进同一套备份。

## 附件与产物文件 {#files}

附件、产物正文、历史版本和对话负载都存成文件，数据库只保存引用。

| 配置 | 默认 | 说明 |
| --- | --- | --- |
| `storage.blobs_root` / `GRASP_BLOBS_ROOT` | `data/blobs` | 文件根目录，产物和消息负载在其 `payloads/sha256/` 下 |
| `storage.max_file_bytes` / `GRASP_MAX_FILE_BYTES` | 134217728（128 MiB） | Agent 单次导入文件的上限，启动时生效 |
| `storage.driver` / `GRASP_STORAGE_DRIVER` | `local` | 目前只实现本地文件系统 |

整个目录要挂在持久卷上。多个 Grasp 实例共用一个数据库时，必须挂载**同一个**目录，并且文件系统支持原子重命名和 fsync，不能用容器临时目录或各实例自己的磁盘。附件目录目前不支持对象存储，S3 只用于下面的工作区归档。

## 工作区归档：本地目录或 S3 {#workspace-archives}

![动画：停止沙箱时工作区打成 gzip 归档并跳过依赖和缓存目录，按 8 MiB 分片上传到 S3，新恢复点校验成功后再淘汰旧点，再次使用时下载最新归档恢复。](/assets/help/video/s3backup-zh.mp4)

Docker 和 Kubernetes 沙箱停止前，Grasp 把工作区打成 gzip 归档并校验，之后才释放容器；再次使用时恢复最新成功的归档。归档不包含 `node_modules`、`.venv`、`__pycache__`、`.cache`、`.pnpm-store` 这类可重建目录。E2B 使用原生快照，不经过这里。生命周期细节见[沙箱生命周期](/help/sandbox-lifecycle/)。

| 配置 | 默认 | 说明 |
| --- | --- | --- |
| `solo_backup.local_dir` / `GRASP_SOLO_BACKUP_DIR` | `data/solo-backups` | 未配置 S3 时的本地目录 |
| `solo_backup.max_bytes` / `GRASP_SOLO_BACKUP_MAX_BYTES` | 4294967296（4 GiB） | 单个压缩归档的上限，超过时沙箱无法停止 |
| `solo_backup.keep` / `GRASP_SOLO_BACKUP_KEEP` | `1` | 每个沙箱保留的成功恢复点，归档和 E2B 快照共用。新点保存成功后才删除旧点 |

### 配置 S3 {#s3}

设置了 `solo_backup.s3.bucket` 就改用 S3，否则使用本地目录。支持 AWS S3 和兼容 S3 接口的服务，例如 MinIO、Ceph RGW，以及各云厂商的 S3 兼容端点。

| YAML | 环境变量 | 默认 | 说明 |
| --- | --- | --- | --- |
| `solo_backup.s3.bucket` | `GRASP_SOLO_BACKUP_S3_BUCKET` | 空 | 存储桶名，设置后启用 S3 |
| `solo_backup.s3.region` | `GRASP_SOLO_BACKUP_S3_REGION` | `us-east-1` | 区域 |
| `solo_backup.s3.endpoint` | `GRASP_SOLO_BACKUP_S3_ENDPOINT` | 空 | 兼容服务的端点，如 `https://minio.example.com:9000`；留空使用该区域的 AWS 端点 |
| `solo_backup.s3.prefix` | `GRASP_SOLO_BACKUP_S3_PREFIX` | 空 | 对象键前缀，必须是相对路径，例如 `prod/solo` |
| `solo_backup.s3.access_key_id` | `GRASP_SOLO_BACKUP_S3_ACCESS_KEY_ID` | 空 | 访问密钥 ID |
| `solo_backup.s3.secret_access_key` | `GRASP_SOLO_BACKUP_S3_SECRET_ACCESS_KEY` | 空 | 访问密钥 |
| `solo_backup.s3.path_style` | `GRASP_SOLO_BACKUP_S3_PATH_STYLE` | `false` | 使用路径式寻址，MinIO 等自建服务通常需要开启 |

AWS S3 示例：

```yaml
solo_backup:
  keep: 1
  s3:
    bucket: grasp-backups
    region: ap-northeast-1
    prefix: prod/solo
```

MinIO 示例，密钥通过环境变量注入：

```dotenv
GRASP_SOLO_BACKUP_S3_BUCKET=grasp-backups
GRASP_SOLO_BACKUP_S3_ENDPOINT=https://minio.example.com:9000
GRASP_SOLO_BACKUP_S3_PATH_STYLE=true
GRASP_SOLO_BACKUP_S3_ACCESS_KEY_ID=grasp
GRASP_SOLO_BACKUP_S3_SECRET_ACCESS_KEY=CHANGE_ME
```

给这组密钥最小权限：对 `bucket/prefix/*` 允许 `s3:PutObject`、`s3:GetObject`、`s3:DeleteObject` 和 `s3:AbortMultipartUpload`。Grasp 按 8 MiB 分片上传，不需要列举存储桶。存储桶要提前建好；需要版本控制或生命周期规则时在存储服务上配置，Grasp 只按 `keep` 删除自己写入的旧恢复点。

修改后重启 Grasp。验证方法：在 Docker 或 Kubernetes 上停止一个 Solo 会话，确认存储桶里出现 `prefix/` 下的新对象，再恢复会话，确认文件回到工作区。鉴权失败会显示为拒绝访问，请先核对端点、区域、路径式寻址和密钥。

## 备份与恢复 {#backup}

| 要备份的内容 | 位置 |
| --- | --- |
| Grasp 数据库 | SQLite 文件，或 MySQL / PostgreSQL 库 |
| 附件与产物文件 | `storage.blobs_root` 整个目录 |
| 工作区归档 | `solo_backup.local_dir`，或 S3 存储桶 |
| 凭据加密主密钥 | `GRASP_SECRETS_KEY`，以及非 production 模式自动生成的 `secrets.key` |
| 智能体配置 | `engine.profiles_root`，默认 `data/profiles` |
| 网关数据库 | Docker 示例为 `gateway.db` |
| 部署配置 | Grasp 与网关的 YAML、`.env` |

最直接的做法是停写后一起备份数据库和文件目录。在线备份时先取数据库快照，再复制文件目录，并保留备份期间引用到的文件。恢复时数据库和文件目录必须来自同一次备份；如果附图显示 `blob:` 或 404，多半是两者不配套。发布栈的目录对应关系见[快速开始](/guide/quick-start/#backup)。

升级后旧数据会在后台迁成文件引用。需要手动确认时，在 `server/` 下执行 `go run ./cmd/migrate-files -config /path/to/config.yaml`，报告无失败且 `deferred=0` 才算全部完成。已迁移的数据库不能直接给旧版本读取，回滚要连同文件目录一起恢复升级前的备份。
