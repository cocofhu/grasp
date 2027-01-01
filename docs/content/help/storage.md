---
title: 数据库、文件存储与备份
navTitle: 存储与备份
description: 配置数据库、S3 和部署密钥，备份并恢复完整安装。
section: deploy
order: 12
keywords: [数据库, MySQL, PostgreSQL, DSN, S3, MinIO, COS, OSS, 备份, sandbox_backup, storage.s3, secrets_key, 恢复]
---

Grasp 将业务文件保存在 **S3 兼容对象存储**。数据库记录权限、队列、回执、租约、版本和文件引用。控制器使用独立临时盘即可从同一安装启动。

## 聊天输出续传 {#chat-stream}

单机和集群启动都要求 Redis。所有 Server 副本必须使用同一安装的数据库和同一 `GRASP_REDIS_URL`。启动脚本默认提供私有实例。GitHub 和 Codex 设备登录请求加密暂存于 Redis，所有副本都可继续轮询。Redis 数据丢失后需重新获取验证码。已授权的凭据保存在数据库。full 和 headless 还使用 Redis 发送通知并暂存聊天输出，包括工具事件。请将它放在受保护的内网中。每轮最后一次写入后，暂存内容保留 24 小时。Gateway 的 `SBGW_REDIS_URL` 单独配置。

切换 Gateway 后，Server 从已确认的位置接回原 Worker，通过原有 WebSocket 继续发送。Redis 失联或缺少分片时，续传会停在缺口前。不要重新发送原请求来补齐内容。已完成的回复仍从会话历史读取。

关闭所有聊天页面后，Server 仍会保存回答。发送时收到的消息号表示请求已受理。最终回答写入数据库后，Server 才按原操作号确认交付。即使确认丢失，换一台 Server 也能读取原回执，回答和用量只记录一次。已暂停等待核对外部操作的队列仍需会话所有者决定。

网络断开后，Server 会核对原任务。原 Worker 仍在运行时，对话会接回已有输出。若进程退出、Runner 重启或沙箱重建，已保存的回答会保留，后续消息可以继续。计算丢失且没有完整结果时，本轮显示为中断。系统不会自动重发提示词或工具请求。

若外部操作已发出但结果未知，该对话会保留排队消息并暂停。请根据调用号核对结果，再决定继续或取消后续消息。其他对话不受影响。

## 数据库 {#database}

| 驱动 | 适用场景 | 配置 |
| --- | --- | --- |
| `mysql` | 复用现有 MySQL 服务 | `database.driver: mysql`，`database.dsn` / `GRASP_DB_DSN` |
| `postgres` | Docker 与 Kubernetes 默认，也支持外接 PostgreSQL | `database.driver: postgres`，`database.dsn` / `GRASP_DB_DSN` |

Docker 与 Kubernetes 示例部署 PostgreSQL 16，为 Grasp 和 Gateway 分别建库并分配账号。直接运行二进制时可以配置外部数据库。首次启动时自动创建表结构。

```dotenv
# MySQL：Grasp 原样使用 DSN，请显式指定字符集与时间解析参数
GRASP_DB_DRIVER=mysql
GRASP_DB_DSN='grasp:PASSWORD@tcp(db.example.com:3306)/grasp?charset=utf8mb4&parseTime=True&loc=Local'

# PostgreSQL：生产环境建议启用 verify-full 校验证书
GRASP_DB_DRIVER=postgres
GRASP_DB_DSN='postgresql://grasp:PASSWORD@db.example.com:5432/grasp?sslmode=verify-full&connect_timeout=10'
```

Server 启动时取得数据库锁，按所选插件的模型执行 GORM `AutoMigrate`，再补齐初始数据。为 Server 账号授予修改表结构的权限。删除列、重命名和数据回填需另行执行 SQL。

沙箱网关**仅支持 PostgreSQL**。设置 `SBGW_DB_DRIVER=postgres`，并通过 `SBGW_DB_DSN` 为每个资源池指定独立数据库。Grasp Server 和网关可以共用 PostgreSQL 实例，但两者的 `sandboxes` 表结构不同，需要分库并分别授予本库的建表、建索引和读写权限。所有网关需配置 `SBGW_REDIS_URL` 登记 Runner 连接归属。Kubernetes 和 E2B 还需固定的 `SBGW_STATE_KEY`，同一资源池的所有副本使用相同配置。

## 凭据加密主密钥 {#secrets-key}

平台凭据（API Key、Git Token 等）在数据库中加密存储，主密钥由 `security.secrets_key` 或 `GRASP_SECRETS_KEY` 提供，格式为 Base64 编码的 32 字节随机值：

```bash
head -c 32 /dev/urandom | base64
```

- 启动时必须提供主密钥。停写后使用 `grasp rotate-secrets` 离线轮换。
- 通过 `GRASP_SANDBOX_SSH_KEY_PATH` 挂载同一把只读 SSH 私钥。启用 SSH 网关时，通过 `GRASP_SSH_GATEWAY_HOST_KEY_PATH` 另行挂载固定主机密钥。
- 主密钥应通过 Secret 或环境变量注入，切勿提交至代码仓库，并须与数据库一并备份。

## 附件与产物文件 {#files}

用户附件、产物正文、历史版本与对话负载均以文件形式存储，数据库仅记录引用路径。

| 配置 | 默认值 | 说明 |
| --- | --- | --- |
| `storage.max_file_bytes` / `GRASP_MAX_FILE_BYTES` | `134217728`（128 MiB） | Agent 单次导入文件大小上限，启动时生效 |

同一部署的所有控制器使用同一个桶和前缀。切换或恢复数据库时，核对桶和前缀是否指向配套的对象。

安装前缀下，`payloads/` 保存消息、产物版本、工作区变更、转发正文及 Agent 和 Git 快照，`attachments/` 保存附件和清理任务，`backups/` 保存沙箱归档，`usage/` 保存待入账报告。

桶需要支持按前缀列举、条件创建、读取字节范围、写入、分段上传和删除。请为未完成的分段上传设置清理策略。不要给仍被数据库引用的对象设置统一过期时间。

## 工作区归档到 S3 {#workspace-archives}

![动画：停止沙箱时工作区打成 gzip 归档并跳过依赖和缓存目录，按 8 MiB 分片上传到 S3，新恢复点校验成功后再淘汰旧点，再次使用时下载最新归档恢复。](/assets/help/video/s3backup-zh.mp4)

Docker 与 Kubernetes 沙箱停止前，Grasp 会将工作区打包为 gzip 归档并完成校验，确认无误后再释放容器；再次使用时自动下载并恢复最新成功归档。归档会排除可重建目录（`node_modules`、`.venv`、`__pycache__`、`.cache`、`.pnpm-store`）。E2B 使用原生快照机制，不经由此路径。完整生命周期见[沙箱生命周期](/help/sandbox-lifecycle/)。

| 配置 | 默认值 | 说明 |
| --- | --- | --- |
| `sandbox_backup.max_bytes` / `GRASP_SANDBOX_BACKUP_MAX_BYTES` | `4294967296`（4 GiB） | 单个压缩归档的大小上限，超限时沙箱将拒绝停止 |
| `sandbox_backup.keep` / `GRASP_SANDBOX_BACKUP_KEEP` | `1` | 每个沙箱保留的成功恢复点数量（归档与 E2B 快照共用）；新点校验成功后才删除旧点 |

### 配置 S3 {#s3}

单机和集群均须配置已存在的 S3 兼容桶。`./start.sh` 可以为本地演示启动独立的 MinIO 容器。

| YAML | 环境变量 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `storage.s3.bucket` | `GRASP_STORAGE_S3_BUCKET` | 必填 | 业务文件存储桶 |
| `storage.s3.region` | `GRASP_STORAGE_S3_REGION` | `us-east-1` | 区域 |
| `storage.s3.endpoint` | `GRASP_STORAGE_S3_ENDPOINT` | 空 | S3 兼容服务端点（如 `https://minio.example.com:9000`）；留空使用对应区域的 AWS 端点 |
| `storage.s3.prefix` | `GRASP_STORAGE_S3_PREFIX` | 空 | 对象键前缀，须为相对路径（如 `prod/conversation`） |
| `storage.s3.access_key_id` | `GRASP_STORAGE_S3_ACCESS_KEY_ID` | 空 | 访问密钥 ID |
| `storage.s3.secret_access_key` | `GRASP_STORAGE_S3_SECRET_ACCESS_KEY` | 空 | 访问密钥 |
| `storage.s3.path_style` | `GRASP_STORAGE_S3_PATH_STYLE` | `false` | 路径式寻址，MinIO 等自建对象存储通常需开启 |

AWS S3 配置示例：

```yaml
sandbox_backup:
  keep: 1
storage:
  s3:
    bucket: grasp-backups
    region: ap-northeast-1
    prefix: prod/conversation
```

MinIO 配置示例（通过环境变量注入密钥）：

```dotenv
GRASP_STORAGE_S3_BUCKET=grasp-backups
GRASP_STORAGE_S3_ENDPOINT=https://minio.example.com:9000
GRASP_STORAGE_S3_PATH_STYLE=true
GRASP_STORAGE_S3_ACCESS_KEY_ID=grasp
GRASP_STORAGE_S3_SECRET_ACCESS_KEY=CHANGE_ME
```

预先创建桶，允许对安装前缀下的对象执行 `s3:PutObject`、`s3:GetObject`、`s3:DeleteObject` 和 `s3:AbortMultipartUpload`。桶还须授予 `s3:ListBucket`，可将 `s3:prefix` 限制到部署前缀。归档按 8 MiB 分片上传。`keep` 只控制沙箱恢复点数量，其他业务对象不可按年龄统一过期。

修改配置后重启 Grasp。选择一个没有活动任务的测试项目，在 Docker 或 Kubernetes 后端停止该项目的沙箱。确认存储桶 `prefix/` 下生成新对象，恢复后核对主工作区和其他工作区的文件、分支与未提交改动。一次备份包括同一沙箱中的多个工作区。保存或恢复时不要按单个会话拆分归档。若鉴权失败，检查端点、区域、`path_style` 与凭据。

## 备份与恢复 {#backup}

| 备份对象 | 位置 |
| --- | --- |
| Grasp 数据库 | PostgreSQL 库 `grasp` 或外部数据库 |
| S3 | 整个 `<prefix>/`，包括未完成的清理、补报记录 |
| 密钥 | `GRASP_SECRETS_KEY`、沙箱 SSH 密钥和可选的 SSH 网关主机密钥 |
| 网关数据库 | 如 Docker 示例中的 `grasp_gateway`。启用加密时还需单独备份 `SBGW_STATE_KEY`。 |
| 部署配置 | Grasp 与沙箱网关的 YAML、`.env` |

暂停写入后，备份同一时间点的数据库、对象版本和 Gateway 状态。另行保留恢复点之后的权限变更和项目删除记录，包含项目 ID、操作时间及目标账号。确保这些记录不会随备份一起回退。

1. 隔离用户流量，停止旧控制节点。将数据库和对象恢复到同一时间点，并核对目标前缀的对象清单。直接覆盖现有前缀可能留下恢复点之后的新对象。
2. 旧备份可能重新授予已撤销的权限，或带回已删除的项目。按独立记录核对当前应有状态，通过正常管理流程重新执行必要的撤权和删除。删除前核对项目 ID 和影响清单。无法确认时保持隔离。
3. 重启服务，复查被撤权账号无法访问、已删除项目不可见，并验证历史消息、附件下载、Agent 版本和沙箱恢复点，再开放用户流量。

新部署使用空数据库和新的 S3 命名空间。此版本不导入旧部署数据。
