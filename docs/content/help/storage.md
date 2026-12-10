---
title: 数据库、文件存储与备份
navTitle: 存储与备份
description: 选择 SQLite、MySQL 或 PostgreSQL，配置附件与产物的本地或 S3 存储，以及工作区备份，规划一致的备份与恢复流程。
section: deploy
order: 12
keywords: [数据库, SQLite, MySQL, PostgreSQL, DSN, S3, MinIO, COS, OSS, 备份, solo_backup, blobs_root, secrets_key, 恢复]
---

Grasp 的持久化数据由四部分组成：**数据库**、**附件与产物文件**、**沙箱工作区归档**以及**凭据加密主密钥**。四者均应落在持久卷或独立外部服务中，并纳入同一备份策略。沙箱网关另行维护独立数据库，用于记录沙箱状态与创建规格。

## 数据库 {#database}

| 驱动 | 适用场景 | 配置 |
| --- | --- | --- |
| `sqlite`（默认） | 单实例部署、本机演示 | `database.path` / `GRASP_DB`，默认 `grasp.db`；容器部署通常设为 `/data/grasp.db` 并挂载持久卷 |
| `mysql` | 复用现有 MySQL 服务 | `database.driver: mysql`，`database.dsn` / `GRASP_DB_DSN` |
| `postgres` | 复用现有 PostgreSQL 服务 | `database.driver: postgres`，`database.dsn` / `GRASP_DB_DSN` |

未显式指定驱动时，以 `postgresql://` 开头的 DSN 会自动识别为 `postgres`，其余非空 DSN 自动识别为 `mysql`。首次启动时自动创建表结构。

```dotenv
# MySQL：Grasp 原样使用 DSN，请显式指定字符集与时间解析参数
GRASP_DB_DRIVER=mysql
GRASP_DB_DSN='grasp:PASSWORD@tcp(db.example.com:3306)/grasp?charset=utf8mb4&parseTime=True&loc=Local'

# PostgreSQL：生产环境建议启用 verify-full 校验证书
GRASP_DB_DRIVER=postgres
GRASP_DB_DSN='postgresql://grasp:PASSWORD@db.example.com:5432/grasp?sslmode=verify-full&connect_timeout=10'
```

沙箱网关的数据库需单独配置（`SBGW_DB_DRIVER`、`SBGW_DB_DSN`）。两端的 `sandboxes` 表结构不同，共用同一数据库实例时须各自创建独立库，并为各自账号授予本库的建表、建索引及读写权限。MySQL 网关亦支持通过 `database.host`、`port`、`user`、`password`、`name` 分项配置，未传额外参数时自动附加 `charset=utf8mb4&parseTime=True&loc=Local`。

## 凭据加密主密钥 {#secrets-key}

工作区凭据（API Key、Git Token 等）在数据库中加密存储，主密钥由 `security.secrets_key` 或 `GRASP_SECRETS_KEY` 提供，格式为 Base64 编码的 32 字节随机值：

```bash
head -c 32 /dev/urandom | base64
```

- **禁止轮换**：更换主密钥后，已加密保存的历史凭据将无法解密。
- **生产环境须显式配置**：仅在非 `production` 模式且使用 SQLite 文件时，Grasp 才会在数据库同级目录自动生成 `secrets.key`；使用 MySQL、PostgreSQL 或处于 `production` 模式时均不自动生成，未配置则无法保存凭据。`./start.sh` 会自动生成一份并写入 `.env`。
- 主密钥应通过 Secret 或环境变量注入，切勿提交至代码仓库，并须与数据库一并备份。

## 附件与产物文件 {#files}

用户附件、产物正文、历史版本与对话负载可存放于本地持久卷或 S3 兼容桶，数据库仅记录引用。

| 配置 | 默认值 | 说明 |
| --- | --- | --- |
| `storage.blobs_root` / `GRASP_BLOBS_ROOT` | `data/blobs` | 文件存储根目录，产物与消息负载存放于 `payloads/sha256/` 下 |
| `storage.max_file_bytes` / `GRASP_MAX_FILE_BYTES` | `134217728`（128 MiB） | Agent 单次导入文件大小上限，启动时生效 |
| `storage.driver` / `GRASP_STORAGE_DRIVER` | `local` | 可选择本地文件系统或 `s3` |

本地驱动使用支持原子重命名和 `fsync` 的持久卷。共享数据库的实例应挂载同一目录。选择 `s3` 时，所有实例使用同一个独占桶前缀，并保留其余应用数据所需的本地卷。

### 使用 S3 存储附件和产物 {#file-s3}

先创建私有桶，设置 `storage.s3.bucket`、`region`、`endpoint`、`prefix` 和 `path_style`。配置可通过对应的 `GRASP_STORAGE_S3_*` 环境变量注入。AWS 可留空 `endpoint`。MinIO 通常使用路径式寻址。腾讯云 COS 使用桶完整名称（带 APPID）、对应区域及 `https://cos.<region>.myqcloud.com`，采用虚拟主机寻址。通过 Secret 注入 `GRASP_STORAGE_S3_ACCESS_KEY_ID` 和 `GRASP_STORAGE_S3_SECRET_ACCESS_KEY`。授权桶上的 `s3:ListBucket`，以及该前缀下的 `s3:GetObject`、`s3:PutObject`、`s3:DeleteObject` 和 `s3:AbortMultipartUpload`。

停止所有写入，备份数据库和原文件目录。用原配置和数据卷运行 `grasp-server storage-migrate /path/to/config.yaml`，成功后才将 `storage.driver` 切为 `s3`。中断后用同一命令续跑，已有对象会重新校验 SHA-256。全新部署可加 `--initialize-empty`。回滚前停止写入，并运行 `grasp-server storage-migrate --to-local /path/to/config.yaml` 补齐切换后写入的文件，再使用本地驱动。两端原件都会保留。

可选启用 `storage.s3.signed_downloads`。通过原权限检查后，下载会跳转到默认有效 5 分钟的签名 URL。用 `public_endpoint` 指定浏览器使用的独立 HTTPS 域名，并用 `signed_url_ttl` 调整有效期。HTML、SVG、PDF 的内联预览及文本预览仍由 Grasp 提供。仅在沙箱可以访问该地址时，才启用独立的 `sandbox_direct`。

## 工作区归档：本地目录或 S3 {#workspace-archives}

![动画：停止沙箱时工作区打成 gzip 归档并跳过依赖和缓存目录，按 8 MiB 分片上传到 S3，新恢复点校验成功后再淘汰旧点，再次使用时下载最新归档恢复。](/assets/help/video/s3backup-zh.mp4)

Docker 与 Kubernetes 沙箱停止前，Grasp 会将工作区打包为 gzip 归档并完成校验，确认无误后再释放容器；再次使用时自动下载并恢复最新成功归档。归档会排除可重建目录（`node_modules`、`.venv`、`__pycache__`、`.cache`、`.pnpm-store`）。E2B 使用原生快照机制，不经由此路径。完整生命周期见[沙箱生命周期](/help/sandbox-lifecycle/)。

| 配置 | 默认值 | 说明 |
| --- | --- | --- |
| `solo_backup.local_dir` / `GRASP_SOLO_BACKUP_DIR` | `data/solo-backups` | 未配置 S3 时的本地归档目录 |
| `solo_backup.max_bytes` / `GRASP_SOLO_BACKUP_MAX_BYTES` | `4294967296`（4 GiB） | 单个压缩归档的大小上限，超限时沙箱将拒绝停止 |
| `solo_backup.keep` / `GRASP_SOLO_BACKUP_KEEP` | `1` | 每个沙箱保留的成功恢复点数量（归档与 E2B 快照共用）；新点校验成功后才删除旧点 |

### 配置 S3 {#s3}

配置 `solo_backup.s3.bucket` 后即切换至 S3 存储，否则使用本地目录。支持 AWS S3 及各类 S3 兼容服务（如 MinIO、Ceph RGW 与公有云 S3 兼容端点）。

| YAML | 环境变量 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `solo_backup.s3.bucket` | `GRASP_SOLO_BACKUP_S3_BUCKET` | 空 | 存储桶名称，设置后启用 S3 |
| `solo_backup.s3.region` | `GRASP_SOLO_BACKUP_S3_REGION` | `us-east-1` | 区域 |
| `solo_backup.s3.endpoint` | `GRASP_SOLO_BACKUP_S3_ENDPOINT` | 空 | S3 兼容服务端点（如 `https://minio.example.com:9000`）；留空使用对应区域的 AWS 端点 |
| `solo_backup.s3.prefix` | `GRASP_SOLO_BACKUP_S3_PREFIX` | 空 | 对象键前缀，须为相对路径（如 `prod/solo`） |
| `solo_backup.s3.access_key_id` | `GRASP_SOLO_BACKUP_S3_ACCESS_KEY_ID` | 空 | 访问密钥 ID |
| `solo_backup.s3.secret_access_key` | `GRASP_SOLO_BACKUP_S3_SECRET_ACCESS_KEY` | 空 | 访问密钥 |
| `solo_backup.s3.path_style` | `GRASP_SOLO_BACKUP_S3_PATH_STYLE` | `false` | 路径式寻址，MinIO 等自建对象存储通常需开启 |

AWS S3 配置示例：

```yaml
solo_backup:
  keep: 1
  s3:
    bucket: grasp-backups
    region: ap-northeast-1
    prefix: prod/solo
```

MinIO 配置示例（通过环境变量注入密钥）：

```dotenv
GRASP_SOLO_BACKUP_S3_BUCKET=grasp-backups
GRASP_SOLO_BACKUP_S3_ENDPOINT=https://minio.example.com:9000
GRASP_SOLO_BACKUP_S3_PATH_STYLE=true
GRASP_SOLO_BACKUP_S3_ACCESS_KEY_ID=grasp
GRASP_SOLO_BACKUP_S3_SECRET_ACCESS_KEY=CHANGE_ME
```

为该组密钥分配最小权限即可：仅需对 `bucket/prefix/*` 授予 `s3:PutObject`、`s3:GetObject`、`s3:DeleteObject` 和 `s3:AbortMultipartUpload`。Grasp 采用 `8 MiB` 分片上传，不需要列举存储桶权限。存储桶需预先创建；如需版本控制或对象生命周期策略请在存储服务侧配置，Grasp 仅按 `keep` 上限清理自身写入的旧恢复点。

修改配置后重启 Grasp。验证方式：在 Docker 或 Kubernetes 后端停止一个 Solo 会话，确认存储桶 `prefix/` 下生成了新对象，随后恢复该会话并核对工作区文件完好。如遇鉴权报错，请优先检查端点、区域、`path_style` 与密钥。

## 备份与恢复 {#backup}

| 备份对象 | 位置 |
| --- | --- |
| Grasp 数据库 | SQLite 文件，或 MySQL / PostgreSQL 库 |
| 附件与产物文件 | 完整的 `storage.blobs_root` 目录，或 `storage.s3` 的桶前缀及对象版本 |
| 工作区归档 | `solo_backup.local_dir` 目录，或 S3 存储桶 |
| 凭据加密主密钥 | `GRASP_SECRETS_KEY`，以及非 `production` 模式自动生成的 `secrets.key` |
| 智能体配置 | `engine.profiles_root`（默认 `data/profiles`） |
| 网关数据库 | 如 Docker 示例中的 `gateway.db` |
| 部署配置 | Grasp 与沙箱网关的 YAML、`.env` |

在同一停写窗口内同步备份数据库与文件目录或 S3 对象版本。建议对桶启用版本控制，生命周期规则应保留数据库和备份仍引用的对象及版本。执行在线备份时，应先获取数据库一致性快照，再复制文件目录并保留快照时间点前后被引用的全部文件。恢复时数据库与文件目录必须来自同一次完整备份；若历史图片显示 `blob:` 或返回 `404`，通常说明数据库与附件目录的备份版本不一致。发布栈各卷目录对应关系见[快速开始](/guide/quick-start/#backup)。

升级后，旧版数据会在后台自动迁移为文件引用。如需手动确认迁移进度，可在 `server/` 目录下执行 `go run ./cmd/migrate-files -config /path/to/config.yaml`，当输出无失败条目且 `deferred=0` 时表示全部完成。已完成迁移的数据库无法被旧版本直接读取，如需回滚，须同时恢复升级前的数据库与文件目录备份。
