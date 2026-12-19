---
title: 数据库、文件存储与备份
navTitle: 存储与备份
description: 选择 SQLite、MySQL 或 PostgreSQL，配置附件目录和 S3 工作区备份，规划一致的备份与恢复流程。
section: deploy
order: 12
keywords: [数据库, SQLite, MySQL, PostgreSQL, DSN, S3, MinIO, COS, OSS, 备份, sandbox_backup, blobs_root, secrets_key, 恢复]
---

Grasp 的持久化数据由四部分组成：**数据库**、**附件与产物文件**、**沙箱工作区归档**以及**凭据加密主密钥**。四者均应落在持久卷或独立外部服务中，并纳入同一备份策略。沙箱网关另行维护独立数据库，用于记录沙箱状态与创建规格。

## 数据库 {#database}

| 驱动 | 适用场景 | 配置 |
| --- | --- | --- |
| `sqlite`（默认） | 单实例部署、本机演示 | `database.path` / `GRASP_DB`，默认 `grasp.db`；容器部署通常设为 `/data/grasp.db` 并挂载持久卷 |
| `mysql` | 复用现有 MySQL 服务 | `database.driver: mysql`，`database.dsn` / `GRASP_DB_DSN` |
| `postgres` | 复用现有 PostgreSQL 服务 | `database.driver: postgres`，`database.dsn` / `GRASP_DB_DSN` |

默认使用 SQLite，连接串须留空。使用网络数据库时，须同时设置驱动和 DSN。Compose 挂载的 SQLite 路径仅在 SQLite 模式下使用。首次启动时自动创建表结构。以下两组配置任选一组。

```dotenv
# MySQL：Grasp 原样使用 DSN，请显式指定字符集与时间解析参数
GRASP_DB_DRIVER=mysql
GRASP_DB_DSN='grasp:PASSWORD@tcp(db.example.com:3306)/grasp?charset=utf8mb4&parseTime=True&loc=Local'

# PostgreSQL：生产环境建议启用 verify-full 校验证书
GRASP_DB_DRIVER=postgres
GRASP_DB_DSN='postgresql://grasp:PASSWORD@db.example.com:5432/grasp?sslmode=verify-full&connect_timeout=10'
```

沙箱网关的数据库需单独配置（`SBGW_DB_DRIVER`、`SBGW_DB_DSN`）。两端的 `sandboxes` 表结构不同，共用同一数据库实例时须各自创建独立库，并为各自账号授予本库的建表、建索引及读写权限。网关使用 MySQL 时，可选择 DSN 或分项配置，两种写法不能混用。分项配置须提供 `database.host`、`user` 和 `name`，可选 `port` 和 `password`。未指定 `params` 时自动附加 `charset=utf8mb4&parseTime=True&loc=Local`。

## 凭据加密主密钥 {#secrets-key}

平台凭据（API Key、Git Token 等）在数据库中加密存储，主密钥由 `security.secrets_key` 或 `GRASP_SECRETS_KEY` 提供，格式为 Base64 编码的 32 字节随机值：

```bash
head -c 32 /dev/urandom | base64
```

- **禁止轮换**：更换主密钥后，已加密保存的历史凭据将无法解密。
- **生产环境须显式配置**：仅在非 `production` 模式且使用 SQLite 文件时，Grasp 才会在数据库同级目录自动生成 `secrets.key`；使用 MySQL、PostgreSQL 或处于 `production` 模式时均不自动生成，未配置则无法保存凭据。`./start.sh` 会自动生成一份并写入 `.env`。
- 主密钥应通过 Secret 或环境变量注入，切勿提交至代码仓库，并须与数据库一并备份。

## 附件与产物文件 {#files}

用户附件、产物正文、历史版本与对话负载均以文件形式存储，数据库仅记录引用路径。

| 配置 | 默认值 | 说明 |
| --- | --- | --- |
| `storage.blobs_root` / `GRASP_BLOBS_ROOT` | `data/blobs` | 文件存储根目录，产物与消息负载存放于 `payloads/sha256/` 下 |
| `storage.max_file_bytes` / `GRASP_MAX_FILE_BYTES` | `134217728`（128 MiB） | Agent 单次导入文件大小上限，启动时生效 |
| `storage.driver` / `GRASP_STORAGE_DRIVER` | `local` | 当前仅支持本地文件系统 |

整个目录须挂载在持久卷上。多个 Grasp 实例共用同一数据库时，必须挂载**同一个**共享目录，且底层文件系统须支持原子重命名与 `fsync`，不能使用容器临时存储或各实例独立磁盘。附件目录目前不支持对象存储，S3 仅用于下文的工作区归档。

## 工作区归档：本地目录或 S3 {#workspace-archives}

![动画：停止沙箱时工作区打成 gzip 归档并跳过依赖和缓存目录，按 8 MiB 分片上传到 S3，新恢复点校验成功后再淘汰旧点，再次使用时下载最新归档恢复。](/assets/help/video/s3backup-zh.mp4)

Docker 与 Kubernetes 沙箱停止前，Grasp 会将工作区打包为 gzip 归档并完成校验，确认无误后再释放容器；再次使用时自动下载并恢复最新成功归档。归档会排除可重建目录（`node_modules`、`.venv`、`__pycache__`、`.cache`、`.pnpm-store`）。E2B 使用原生快照机制，不经由此路径。完整生命周期见[沙箱生命周期](/help/sandbox-lifecycle/)。

| 配置 | 默认值 | 说明 |
| --- | --- | --- |
| `sandbox_backup.local_dir` / `GRASP_SANDBOX_BACKUP_DIR` | `data/sandbox-backups` | 未配置 S3 时的本地归档目录 |
| `sandbox_backup.max_bytes` / `GRASP_SANDBOX_BACKUP_MAX_BYTES` | `4294967296`（4 GiB） | 单个压缩归档的大小上限，超限时沙箱将拒绝停止 |
| `sandbox_backup.keep` / `GRASP_SANDBOX_BACKUP_KEEP` | `1` | 每个沙箱保留的成功恢复点数量（归档与 E2B 快照共用）；新点校验成功后才删除旧点 |

### 配置 S3 {#s3}

配置 `sandbox_backup.s3.bucket` 后即切换至 S3 存储，否则使用本地目录。支持 AWS S3 及各类 S3 兼容服务（如 MinIO、Ceph RGW 与公有云 S3 兼容端点）。

| YAML | 环境变量 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `sandbox_backup.s3.bucket` | `GRASP_SANDBOX_BACKUP_S3_BUCKET` | 空 | 存储桶名称，设置后启用 S3 |
| `sandbox_backup.s3.region` | `GRASP_SANDBOX_BACKUP_S3_REGION` | `us-east-1` | 区域 |
| `sandbox_backup.s3.endpoint` | `GRASP_SANDBOX_BACKUP_S3_ENDPOINT` | 空 | S3 兼容服务端点（如 `https://minio.example.com:9000`）；留空使用对应区域的 AWS 端点 |
| `sandbox_backup.s3.prefix` | `GRASP_SANDBOX_BACKUP_S3_PREFIX` | 空 | 对象键前缀，须为相对路径（如 `prod/conversation`） |
| `sandbox_backup.s3.access_key_id` | `GRASP_SANDBOX_BACKUP_S3_ACCESS_KEY_ID` | 空 | 访问密钥 ID |
| `sandbox_backup.s3.secret_access_key` | `GRASP_SANDBOX_BACKUP_S3_SECRET_ACCESS_KEY` | 空 | 访问密钥 |
| `sandbox_backup.s3.path_style` | `GRASP_SANDBOX_BACKUP_S3_PATH_STYLE` | `false` | 路径式寻址，MinIO 等自建对象存储通常需开启 |

AWS S3 配置示例：

```yaml
sandbox_backup:
  keep: 1
  s3:
    bucket: grasp-backups
    region: ap-northeast-1
    prefix: prod/conversation
```

MinIO 配置示例（通过环境变量注入密钥）：

```dotenv
GRASP_SANDBOX_BACKUP_S3_BUCKET=grasp-backups
GRASP_SANDBOX_BACKUP_S3_ENDPOINT=https://minio.example.com:9000
GRASP_SANDBOX_BACKUP_S3_PATH_STYLE=true
GRASP_SANDBOX_BACKUP_S3_ACCESS_KEY_ID=grasp
GRASP_SANDBOX_BACKUP_S3_SECRET_ACCESS_KEY=CHANGE_ME
```

为该组密钥分配最小权限即可：仅需对 `bucket/prefix/*` 授予 `s3:PutObject`、`s3:GetObject`、`s3:DeleteObject` 和 `s3:AbortMultipartUpload`。Grasp 采用 `8 MiB` 分片上传，不需要列举存储桶权限。存储桶需预先创建；如需版本控制或对象生命周期策略请在存储服务侧配置，Grasp 仅按 `keep` 上限清理自身写入的旧恢复点。

修改配置后重启 Grasp。选择一个没有活动任务的测试项目，在 Docker 或 Kubernetes 后端停止该项目的沙箱。确认存储桶 `prefix/` 下生成新对象，恢复后核对默认目录和子工作区的文件、分支与未提交改动。一次备份包括同一沙箱中的多个工作区。保存或恢复时不要按单个会话拆分归档。若鉴权失败，检查端点、区域、`path_style` 与凭据。

## 备份与恢复 {#backup}

| 备份对象 | 位置 |
| --- | --- |
| Grasp 数据库 | SQLite 文件，或 MySQL / PostgreSQL 库 |
| 附件与产物文件 | 完整的 `storage.blobs_root` 目录 |
| 工作区归档 | `sandbox_backup.local_dir` 目录，或 S3 存储桶 |
| 凭据加密主密钥 | `GRASP_SECRETS_KEY`，以及非 `production` 模式自动生成的 `secrets.key` |
| 智能体配置 | `engine.profiles_root`（默认 `data/profiles`） |
| 网关数据库 | 如 Docker 示例中的 `gateway.db` |
| 部署配置 | Grasp 与沙箱网关的 YAML、`.env` |

最稳妥的做法是在停写窗口内同步备份数据库与文件目录。执行在线备份时，应先获取数据库一致性快照，再复制文件目录并保留快照时间点前后被引用的全部文件。恢复时数据库与文件目录必须来自同一次完整备份；若历史图片显示 `blob:` 或返回 `404`，通常说明数据库与附件目录的备份版本不一致。发布栈各卷目录对应关系见[快速开始](/guide/quick-start/#backup)。

本版不能直接复用旧库。首次启动时，为 Grasp 和网关分别创建空数据库，使用独立的存储卷和沙箱资源。旧会话、工作流和产物保留在旧实例中。回退时使用原版本及同一批备份中的数据库、文件和密钥。
