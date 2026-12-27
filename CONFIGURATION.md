# Grasp 与沙箱配置

一次部署维护两份配置：**Grasp 的平台配置**和**所选沙箱后端的 gateway 配置**。E2B 和 Kubernetes 各有独立示例，只复制正在使用的后端；不要把它们写进同一份 gateway 文件。

Grasp 默认跟随网关：镜像为空、内存覆盖为 `0`。镜像、模板和资源在 gateway 配置一次即可。本文对应当前源码；新配置需要与本次更新后的 Grasp / gateway 二进制一起使用，不适用于尚未包含该变更的发布镜像。

## 先选配置文件

| 文件 | 配置什么 | 示例 |
| --- | --- | --- |
| `grasp.yaml` | 平台地址、数据库、鉴权、网关连接、会话保留策略 | [Grasp 完整示例](deploy/grasp/config.example.yaml)；[E2B Compose 配套示例](sandbox-gateway/deploy/e2b/grasp.example.yaml) |
| `gateway.docker.yaml` | Docker 镜像、网络、资源 | [Docker 示例](sandbox-gateway/gateway/config.docker.example.yaml) |
| `gateway.kubernetes.yaml` | K8s 镜像、集群、PVC、资源与调度 | [Kubernetes 示例](sandbox-gateway/gateway/config.kubernetes.example.yaml) |
| `gateway.e2b.yaml` | E2B API、沙箱代理地址、准备好的模板 | [E2B 示例](sandbox-gateway/deploy/e2b/gateway.example.yaml) |

后三份 **三选一**。Grasp 不保存 E2B API key、templateID、kubeconfig 或 StorageClass，这些属于 gateway。沙箱内部的 Agent、SSH、IDE 和浏览器运行配置由 Grasp 下发。

## 配置放在哪里、谁覆盖谁

- Grasp：`CONFIG_PATH` 指定 YAML，默认 `config.yaml`；首个命令行参数可覆盖路径。文件不存在时使用环境变量和程序默认值。
- Gateway：`-config` 优先于 `SBGW_CONFIG`。两者都未指定时，若存在镜像约定路径 `/etc/sandbox-gateway/config.yaml` 则加载它，否则使用 Docker 默认值及环境变量（启动日志会提示）；指定的文件必须存在。文件只接受一个 YAML 文档和一个匹配 `driver` 的后端段。
- 普通配置：非空环境变量 > YAML > 程序默认值。Gateway 会拒绝未知字段、未知 `SBGW_*` 变量及其他后端的配置；无效数字/布尔值也会报错，不会静默忽略。
- 设置页管理的参数：环境变量 > 数据库保存值 > YAML > 默认值。环境变量会锁定相应字段；已有内存覆盖需要在设置页改回 `0` 才会跟随网关。
- Compose `.env` 只是编排输入，须由 `environment` 或挂载文件传入程序。模板和资源只支持 YAML，密钥建议通过环境变量注入。修改 gateway 配置或进程环境后重启服务。

## 默认配置是什么

| 项目 | 程序默认值 | 说明 |
| --- | --- | --- |
| Grasp 监听 | `8080` | 浏览器的 UI 与 API。Runner 的 WSS 登记入口由本池 Gateway 提供 |
| Grasp 资源池 | 必填 | Server 逐池调用控制 API，Runner 通过 WSS 连接本池 Gateway |
| Grasp image | 空 | 使用网关默认镜像或模板 |
| Grasp 内存覆盖 | `0` | 使用所选环境的内存 |
| Docker/K8s 镜像 | `universal-sandbox:local` | 发布栈通过 `SANDBOX_IMAGE` 给 Docker 网关指定镜像 |
| Docker 默认资源 | 不限制 | 不加 `--cpus`/`--memory`，沙箱共享宿主 CPU 与内存 |
| K8s 默认资源 | `2 CPU / 4096 MiB / 25 GiB` | 各自后端独立配置 |
| Docker/K8s 资源上限 | `8 CPU / 16384 MiB / 500 GiB` | Docker 的磁盘字段不建立配额；K8s 用于 PVC |
| E2B 模板与资源 | **无内置模板或规格** | 必须填实际构建结果；示例的 `2 / 3072 / 20` 只是示例 |
| E2B API 地址 | **无默认值，必填** | 自建填自己的 API；云服务显式填 `https://api.e2b.app` |

## 可直接复制的默认示例

下面是同机运行 Grasp 与 Docker gateway 的两份最小 YAML。完整部署还需准备 runtime bundle、登录账号及稳定加密密钥，见 [开发指南](CONTRIBUTING.md) 与 [Grasp 完整示例](deploy/grasp/config.example.yaml)。

`grasp.yaml`：

```yaml
server:
  port: 8080
  mcp_listen: ":8094"
  mcp_advertise: http://host.docker.internal:8094
sandbox:
  pools:
    - id: local
      control_url: http://127.0.0.1:8090
      api_key_env: GRASP_GATEWAY_SECRET
  sandbox_memory_mb: 0
```

`gateway.docker.yaml`：

```yaml
driver: docker
docker:
  image: universal-sandbox:local
  resources:
    default: {cpuCores: 0, memoryMB: 0, diskGi: 0}
    max: {cpuCores: 8, memoryMB: 16384, diskGi: 500}
```

使用同一提交构建 Server、Gateway、运行时包和等级 5 的沙箱镜像。每个池配置独立的数据库、存储目录和至少 32 字节的随机密钥。Server 的 `api_key_env` 和 Gateway 的 `SBGW_API_KEYS` 使用同一池密钥。Docker 示例使用 `SBGW_CONTROL_ADDR=127.0.0.1:8090` 和 `SBGW_POOL_ID=local`。

沙箱内 Runner 仅向本池 `SBGW_RUNNER_URL` 建立一条出站 WSS。Gateway 核对池、实例、分配和启动代次。Server 从控制接口取得 `runnerOnline` 和 `runtimeBinding`，通过同一池的 HTTP/1.1 升级请求访问各服务。Kubernetes 和 E2B 的任一已配置副本均可接入项目流量。入口按 Redis 归属最多转发一次。启动包短授权、注册凭据、池密钥及平台工具授权各自独立。

本机 Docker 用 `./start.sh dev` 自动生成证书。Gateway 可直接终止 TLS，或在受保护的后端监听并由入口代理转发 `/runner` 的 WebSocket 升级。私钥仅存放在 TLS 终止端。

完整部署步骤见 [Docker](sandbox-gateway/deploy/docker/README.md)、[Kubernetes](sandbox-gateway/deploy/k8s/README.md) 和 [E2B](sandbox-gateway/deploy/e2b/README.md) 指南。K8s 使用 [独立 K8s 文件](sandbox-gateway/gateway/config.kubernetes.example.yaml)，由 Gateway 访问 Kubernetes API。

## 使用 PostgreSQL

Docker Compose 和 Kubernetes 示例使用一个 PostgreSQL 16 实例。Grasp 与 Gateway 的 `sandboxes` 表结构不同，各自使用独立的库和同名账号 `grasp`、`grasp_gateway`。首次启动时由 `deploy/postgres/init.sql` 初始化，应用都没有数据库管理员权限。

`./start.sh -d` 使用 `.localdata/postgres` 和 `.localdata/postgres.env`，开发模式使用 `.devdata` 下的同名路径。数据库只绑定本机 `127.0.0.1:15432`，可在 `.env` 设置 `GRASP_LOCAL_POSTGRES_PORT`。请备份两个库并单独保护密码文件。初始化脚本只在首次启动空数据目录时执行。

直接运行 Server 与 Gateway 时，可通过以下变量连接独立部署的 PostgreSQL。启用 `server.cluster` 时必须显式设置 `database.dsn` 或 `GRASP_DB_DSN`，所有控制面节点连接同一个库。生产环境建议使用 `sslmode=verify-full`，按数据库服务提供的 CA 配置证书校验。

```dotenv
GRASP_DB_DRIVER=postgres
GRASP_DB_DSN='postgresql://grasp:PASSWORD@db.example.com:5432/grasp?sslmode=verify-full&connect_timeout=10'
SBGW_DB_DRIVER=postgres
SBGW_DB_DSN='postgresql://grasp_gateway:PASSWORD@db.example.com:5432/grasp_gateway?sslmode=verify-full&connect_timeout=10'
```

YAML 中在各自的 `database` 段设置 `driver: postgres` 和 `dsn`。DSN 支持 URI 或 `host=… dbname=…` 形式。Grasp 使用 PostgreSQL 时通过 `GRASP_SECRETS_KEY` 或 `security.secrets_key` 提供稳定的凭据加密密钥。

首次安装使用空数据库和新的 S3 命名空间。请同步备份数据库、S3 和部署密钥。详见[文件存储与恢复](plugins/storage/FILE_STORAGE.md)。

## Grasp 平台配置

以下是常用部署项。全部已登记的环境变量、YAML 路径与类型见由代码生成的 [docs/reference/CONFIGURATION.md](docs/reference/CONFIGURATION.md)；配置示例见 [deploy/grasp/config.example.yaml](deploy/grasp/config.example.yaml)。

### 插件私有配置

Grasp 启动时按插件目录名分发 `plugins` 下的配置。只有入选且主动读取配置的插件会校验自己的配置段。修改后需重启。数据库连接池与 Redis 地址沿用各自的部署配置。

例如，[工作区改动](plugins/workspace-changes/README.md) 默认每分钟检查一次待回收归档。以下配置将间隔改为五分钟。间隔必须是正时长。

```yaml
plugins:
  workspace-changes:
    cleanup_interval: 5m
```

### 平台入口与存储

| YAML 路径 | 环境变量 | 程序默认值 | 用途 |
| --- | --- | --- | --- |
| `server.port` | `GRASP_PORT` | `8080` | Grasp HTTP 监听端口 |
| `server.deployment_mode` | `GRASP_DEPLOYMENT_MODE` | `development` | 部署模式；发布脚本使用 `local-demo`，共享部署配置 `production` |
| `server.public_advertise` | `GRASP_PUBLIC_ADVERTISE` | `http://localhost:<port>` | 用户浏览器可访问的平台来源 |
| `server.trusted_proxies` | `GRASP_TRUSTED_PROXIES` | `127.0.0.1, ::1` | 可以提供客户端 IP 的反向代理地址或 CIDR，环境变量用逗号分隔 |
| `server.mcp_listen` | `GRASP_MCP_LISTEN` | `:8094` | Runner 受限 HTTP 监听，修改后重启 Server |
| `server.mcp_advertise` | `GRASP_MCP_ADVERTISE` | `http://host.docker.internal:8094` | Runner 可达的唯一 HTTP(S) 源地址。留空时使用受限监听端口 |
| `server.frame_ancestors` | `GRASP_FRAME_ANCESTORS` | 空 | 允许嵌入平台页面的门户来源；空表示不允许嵌入 |
| `database.driver` | `GRASP_DB_DRIVER` | `postgres` | 可显式选择 `mysql` |
| `database.dsn` | `GRASP_DB_DSN` | `postgresql://grasp@127.0.0.1:15432/grasp?sslmode=disable` | 自定义 PostgreSQL 连接或 MySQL DSN |
| `auth.session_ttl` | `GRASP_AUTH_SESSION_TTL` | `168h` | 登录会话有效期 |
| `security.secrets_key` | `GRASP_SECRETS_KEY` | 必填 | 稳定的凭据加密主密钥 |
| `sandbox.ssh_key_path` | `GRASP_SANDBOX_SSH_KEY_PATH` | 必填 | 只读挂载的沙箱 SSH 私钥 |
| `storage.s3.bucket` | `GRASP_STORAGE_S3_BUCKET` | 必填 | 所有持久化业务文件共用的 S3 兼容桶，访问密钥由部署侧注入 |
| `storage.max_file_bytes` | `GRASP_MAX_FILE_BYTES` | `134217728`（128 MiB） | 单个文件导入上限 |
| `storage.s3.prefix` | `GRASP_STORAGE_S3_PREFIX` | 空 | 与安装 ID 一起划分对象命名空间 |
| `sandbox_backup.max_bytes` | `GRASP_SANDBOX_BACKUP_MAX_BYTES` | `4294967296`（4 GiB） | 单个压缩备份上限 |
| `sandbox_backup.keep` | `GRASP_SANDBOX_BACKUP_KEEP` | `1` | 每个沙箱保留的成功恢复点，文件备份和 E2B 快照共用；取消运行删除全部 |

只向 Runner 开放本池 Gateway 和这个受限入口。跨信任边界时，为受限入口配置独立 HTTPS 域名，将流量转到 `mcp_listen`。地址只含协议、主机和可选端口。浏览器入口、Gateway 控制端口和 Server 的包读取端口对沙箱关闭。更换监听时先准备新入口，再切换下发地址。新地址从下一轮起生效，已开始的轮次保留原地址。

受限入口仅接收 `POST /mcp/sessions/:sessionId` 的工具枚举与调用，以及启用产物引用时的 `GET /mcp/sessions/:sessionId/references/:refId`。后者要求 `read_reference` 授权和本会话已附加的产物版本。禁止代理记录 Authorization 头。用不带凭据的 POST 检查监听应得 401，访问 `/api/live` 应得 404。

`GRASP_PUBLIC_ADVERTISE` 面向浏览器。独立预览域名由 Server 通过 `preview.expose.subdomain.base_url` 配置。

## 首次创建管理员

使用空的 Grasp 数据库、Gateway 数据库和持久卷部署。各部署使用自己的 Gateway 资源范围。以发布镜像启动后，运行 `./start.sh setup-code` 获取安装码。源码栈使用 `./start.sh dev setup-code`。在登录页填入安装码、用户名和密码。安装码有效期为 30 分钟，创建首位管理员后即失效。登录后在账号设置修改密码，管理员可管理其他账号。

通过反向代理部署时，必须在 `server.trusted_proxies` 或 `GRASP_TRUSTED_PROXIES` 中配置 Grasp 实际看到的代理 IP 或专用网段，并由代理设置可信客户端 IP 头。否则代理后的用户会共用来源 IP 的登录额度。直连部署可设置 `server.trusted_proxies: []`。修改后需重启 Grasp。

限流窗口为 1 分钟。首次设置、登录和密码修改共用每个来源 IP 的 10 次额度。同一来源对同一账号的登录和密码修改最多 5 次。

### 配置 Gateway 与选择环境

| YAML 路径 | 环境变量 | 程序默认值 | 用途 |
| --- | --- | --- | --- |
| `sandbox.pools` | `GRASP_SANDBOX_POOLS` | Server 启动时必填 | 非空 YAML 或 JSON 数组 |
| `sandbox.default_pool` | `GRASP_SANDBOX_DEFAULT_POOL` | 单池时自动选择 | 多池时必填，已有沙箱保留绑定 |
| `sandbox.env` | `GRASP_SANDBOX_ENV` | 空 map | 传给沙箱的非敏感环境选项；环境变量入口使用 `K=V,K2=V2` 格式 |
| `sandbox.acp_env` | — | 空 map | Agent 的非敏感环境选项；配置加载末尾合并到 `sandbox.env`，同名时 `acp_env` 覆盖已有值，建议避免重复键 |
| `sandbox.work_dir` | `GRASP_SANDBOX_WORK_DIR` | 空，使用系统临时目录 | Grasp 宿主侧暂存配置包的目录，不是沙箱内工作目录 |
| `sandbox.runtime_bundle` | `GRASP_SANDBOX_RUNTIME_BUNDLE` | `/app/sandbox-runtime/sandbox-runtime.tgz` | Grasp 下发的运行时包；服务端镜像已包含该文件，直接运行二进制时要提供实际构建产物 |

每个资源池需要唯一 `id` 和 `control_url`。控制地址仅含 HTTP(S) 协议、主机和可选端口。HTTP 仅用于回环或受保护的内部网络。HTTPS 按主机名验证证书，默认信任系统根证书。设置 `ca_file` 时，仅该池使用文件内的 PEM 证书作为信任根。该文件与 Runner 注册用的 `SBGW_RUNNER_CA_FILE` 分开。

每池通过 `api_key_env` 或 `api_key` 二选一配置独立凭据，与该 Gateway 的 `SBGW_API_KEYS` 一致。业务侧可在创建时指定已授权的池，未指定时使用默认池。找不到指定池或控制请求失败时不会改投其他池。可选 `profile` 指定资源环境，`preview_expose` 指定该池的独立预览域名。修改列表后重启 Grasp。更多说明见 [Gateway 部署](sandbox-gateway/GATEWAY.md)。

**沙箱镜像只在 gateway 配置**：Docker/K8s 用 `image` 与可选 `profiles`，E2B 用 `defaultTemplate` 与 `templates`。Grasp 创建时不传镜像，只在命名连接指定 `profile` 时传环境名；所有 Agent 后端共用同一环境。网关通过 `GET /api/v1/capabilities` 公布 `defaultImage` 和 `profiles`，Grasp 启动日志与 `doctor` 会显示该值。

### 资源、并发与超时

| YAML 路径 | 环境变量 | 程序默认值 | 含义 / 设置页 |
| --- | --- | --- | --- |
| `sandbox.sandbox_memory_mb` | `GRASP_SANDBOX_MEMORY_MB` | `0` | 跟随网关/模板；非零覆盖至少 `1024 MiB`，环境变量会锁定设置页 |
| `sandbox.max_sandboxes` | — | `15` | 所有后端共用的沙箱并发上限，可在设置页调整。创建、恢复、运行中和未完成回收的沙箱均占用名额 |
| `sandbox.idle_ttl_minutes` | — | `360 分钟` | 仅 E2B：模型回合结束且无排队请求后开始计时，到期保存并释放运行资源；页面、预览和普通终端访问不续期。Grasp SSH 网关上的 IDE 连接会延后回收，最后一个连接断开后重新计时。设置页可改，会话/运行可单独开启「永不自动回收」。Docker/K8s 不因空闲回收 |
| `sandbox.memory_trim_idle_minutes` | `GRASP_SANDBOX_MEMORY_TRIM_IDLE_MIN` | `10 分钟` | 仅 E2B：模型回合结束后多久首次清理沙箱页面缓存并整理内存，让空闲内存还给主机大页池；负数关闭 |
| `sandbox.memory_trim_interval_minutes` | `GRASP_SANDBOX_MEMORY_TRIM_INTERVAL_MIN` | `30 分钟` | 沙箱持续空闲时再次清理的间隔 |
| `sandbox.memory_trim_min_cache_mb` | `GRASP_SANDBOX_MEMORY_TRIM_MIN_CACHE_MB` | `1024` | 页面缓存低于该值（MiB）时跳过清理 |
| `sandbox.chat_idle_timeout_seconds` | `GRASP_CHAT_IDLE_SEC` | `1200 秒` | Agent 无输出且无 CPU/IO 活动的时限；设置页以分钟显示，默认 `20 分钟` |
| `sandbox.sandbox_create_timeout_seconds` | `GRASP_SANDBOX_CREATE_TIMEOUT_SEC` | `1200 秒` | Grasp 等待沙箱创建就绪的时限，应不小于 gateway 的 finalize 时限 |

Grasp 默认不覆盖 CPU、内存或磁盘。设置页将内存填回 `0` 会清除覆盖，后续创建跟随网关；已存在的沙箱不会调整规格。E2B 的非零内存必须等于选中模板的规格，Docker/K8s 则受各自的 `resources.max` 限制。

可在设置页调整沙箱空闲时长和容量。同一项目中的会话共享沙箱，后台探测失败时保留资源。

Docker/K8s 只在手动停止时保存并校验工作区归档，再删除运行资源（K8s 包括 PVC），空闲不回收；E2B 空闲到期或停止时等完整快照持久化后暂停，不重复打包文件。`sandbox_backup.keep` 默认 1；运行中无周期备份，恢复始终使用最新成功版本。完整失败、恢复和取消语义见 [沙箱生命周期](docs/content/help/sandbox-lifecycle.md)。

### 浏览器与其他平台选项

选中 `desktop-browser` 时，插件从 YAML 读取以下可选参数。

| YAML 路径 | 程序默认值 | 用途 |
| --- | --- | --- |
| `plugins.desktop-browser.max_tabs` | `16` | 浏览器预览 tab 总量上限 |
| `plugins.desktop-browser.max_tabs_per_container` | `1` | 每个沙箱桌面的 tab 数；同一沙箱的访问者共享桌面 |
| `plugins.desktop-browser.tab_idle_ttl_seconds` | `300 秒` | 空闲 tab 保留时间 |
| `plugins.desktop-browser.container_idle_ttl_seconds` | `600 秒` | 没有 tab 时清理缓存的 CDP 连接，不销毁沙箱 |
| `plugins.desktop-browser.desktop_idle_ttl_seconds` | `0` | 没人观看时释放预览页面的时限；平台打开的页面关闭，Agent 自己的页面只断开连接；`0` 表示随沙箱保留 |

GitHub 设备码登录（`github.oauth_client_id`，默认空）、Codex 登录续期（`codex_login`）和附件和沙箱归档用的 S3 存储（`storage.s3`）的字段与默认值见 [完整环境变量表](docs/reference/CONFIGURATION.md)。OpenCode 模型目录由 `sandbox.opencode_catalog_url` / `GRASP_OPENCODE_CATALOG_URL` 指定，未配置时使用 `https://models.dev/api.json`。

## Gateway 公共配置

这些字段可用于任何后端。资源与镜像字段分别位于 `docker`、`kubernetes` 或 `e2b`，不放在公共段。

| YAML 路径 | 环境变量 | 默认值 | 用途 |
| --- | --- | --- | --- |
| `driver` | `SBGW_DRIVER` | `docker` | `docker` / `kubernetes` / `e2b`；环境变量与文件不能冲突 |
| `server.finalizeTimeoutSeconds` | `SBGW_FINALIZE_TIMEOUT_SEC` | `1200` | 创建/重装就绪期限 |
| `database.driver` | `SBGW_DB_DRIVER` | `postgres` | Gateway 只支持 PostgreSQL |
| `database.dsn` | `SBGW_DB_DSN` | 必填 | Gateway 专用数据库 |
| — | `GRASP_BOOTSTRAP_ADDR` | 必填 | Server 仅向 Gateway 开放的内部只读监听地址，如 `127.0.0.1:8092` |
| — | `SBGW_BOOTSTRAP_ADDR` | 必填 | 本池 Gateway 的独立下载监听地址，如 `:8091` |
| — | `SBGW_BOOTSTRAP_URL` | 必填 | 沙箱可达的本池 HTTP(S) 源地址，不含路径。跨主机使用受信任的 HTTPS |
| — | `SBGW_BOOTSTRAP_SOURCE` | 必填 | Gateway 可达的 Server 内部 HTTP(S) 源地址，不含路径，可经负载均衡切换副本 |
| — | `SBGW_CONTROL_ADDR` | 必填 | Gateway 内部 HTTP 监听地址。Docker 只支持单副本和回环 IP，如 `127.0.0.1:8090` |
| — | `SBGW_REDIS_URL` | 必填 | 全部驱动在 Redis 中登记 Runner 连接归属。同池副本共用地址。Kubernetes 与 E2B 还用它协调生命周期和定期任务 |
| — | `SBGW_REPLICA_ID` | 多副本必填 | 本机唯一副本名，使用 1–63 位字母、数字、下划线或连字符。Docker 禁用 |
| — | `SBGW_REPLICA_ORIGINS` | 多副本必填 | 同池完整映射，如 `a=https://gw-a.internal,b=https://gw-b.internal`。每个私有 HTTPS 源直达指定副本的控制入口，证书由系统信任。Docker 禁用 |
| — | `SBGW_STATE_KEY` | Kubernetes 及 E2B 必填 | 32 字节随机密钥的 Base64，同池副本须相同 |
| `auth.apiKeys` | `SBGW_API_KEYS` | 必填 | 每个 Gateway 只配置一个独立密钥 |
| — | `SBGW_POOL_ID` | 必填 | Server 上登记的资源池 ID |
| — | `SBGW_RUNNER_URL` | 必填 | 本池稳定入口，如 `wss://pool.example.com/runner` |
| — | `SBGW_RUNNER_ADDR` | 必填 | Gateway 独立注册监听地址，如 `:8093` |
| — | `SBGW_RUNNER_TLS_DIR` | 空 | Gateway 直接终止 TLS 时设置，目录含 `tls.crt` 和 `tls.key` |
| — | `SBGW_RUNNER_CA_FILE` | 空 | 下发给沙箱的注册入口公有 CA 证书，PEM 格式 |
| `orphanGC.enabled` | `SBGW_ORPHAN_GC_ENABLED` | `false` | 清理无数据库记录的本部署工作负载 |
| `orphanGC.intervalSeconds` | `SBGW_ORPHAN_GC_INTERVAL_SEC` | `300` | 扫描间隔 |
| `orphanGC.minAgeSeconds` | `SBGW_ORPHAN_GC_MIN_AGE_SEC` | `600` | 最小清理年龄；`0` 无年龄限制 |
| — | `SBGW_LOG_LEVEL` | `info` | 网关日志级别，仅环境变量 |
| — | `SBGW_LOG_PRETTY` | `false` | 网关日志人类可读格式，仅环境变量 |

时间单位为秒，内存 MiB，磁盘 GiB。

## Docker 配置

只在 `driver: docker` 时使用 [Docker 文件](sandbox-gateway/gateway/config.docker.example.yaml)。

| `docker` 字段 | 环境变量 | 默认值 | 用途 |
| --- | --- | --- | --- |
| `image` | `SBGW_DOCKER_IMAGE` | `universal-sandbox:local` | 真实 OCI 镜像 |
| `network` | `SBGW_DOCKER_NETWORK` | 空 | Docker 网络 |
| `shmSize` | — | `1g` | 沙箱容器共享内存 |

Gateway 首次启动时生成安装 ID 并写入数据库。Docker 容器、Kubernetes 工作负载和 E2B 恢复记录使用该 ID 确定归属。重启时应保留 Gateway 数据库。
| `resources.default` | — | CPU `0`、memory `0`、disk `0` | 请求省略资源时采用；`0` 表示不限制；字段为 `cpuCores/memoryMB/diskGi` |
| `resources.max` | — | CPU `8`、memory `16384`、disk `500` | API 请求上限；不等于 Docker 磁盘配额 |
| `profiles` | — | `{}` | 可选 `名称: {image: OCI镜像}`，供 Grasp 命名连接选择 |

## Kubernetes 配置

只在 `driver: kubernetes` 时使用 [K8s 文件](sandbox-gateway/gateway/config.kubernetes.example.yaml)。资源由自己的 `kubernetes.resources` 定义，与 Docker 无关。

| `kubernetes` 字段 | 环境变量 | 默认值 | 用途 |
| --- | --- | --- | --- |
| `image` | `SBGW_K8S_IMAGE` | `universal-sandbox:local` | 节点可获取的 OCI 镜像 |
| `inCluster` | `SBGW_K8S_IN_CLUSTER` | `false` | 使用 Pod service account |
| `kubeconfig` | `SBGW_K8S_KUBECONFIG` | 空 | 留空使用标准 kubeconfig / in-cluster 发现 |
| `namespace` | `SBGW_K8S_NAMESPACE` | `sandboxes` | 沙箱所在 namespace |
| `storageClass` | `SBGW_K8S_STORAGE_CLASS` | 空 | 使用集群默认 StorageClass |
| `pvcAnnotations` | — | `{}` | 新建 PVC 的注解 |
| `imagePullSecret` | — | 空 | 私有镜像仓库 Secret |
| `imagePullPolicy` | `SBGW_K8S_IMAGE_PULL_POLICY` | `IfNotPresent` | `Always` / `IfNotPresent` / `Never` |
| `resources.default` / `resources.max` | — | `2/4096/25` / `8/16384/500` | CPU、内存、PVC 容量；字段为 `cpuCores/memoryMB/diskGi` |
| `cpuRequestCores` / `memoryRequestMB` | — | `0.25` / `512` | 调度 request，固定值优先；填 `0` 才使用对应比例 |
| `cpuRequestRatio` / `memoryRequestRatio` | — | `0.25` / `0.25` | `request = limit × ratio`，范围 `(0,1]`，驱动应用最小 request 保护 |
| `profiles` | — | `{}` | 可选环境名到 OCI 镜像映射 |

## E2B 模板与连接配置

只在 `driver: e2b` 时使用 [E2B 文件](sandbox-gateway/deploy/e2b/gateway.example.yaml)。**没有 Docker 镜像字段、K8s 资源字段或隐式云服务域名。**

```yaml
driver: e2b
e2b:
  apiURL: https://api.e2b.example.com
  sandboxURL: https://sandbox.e2b.example.com
  templates:
    standard:
      templateID: replace-with-build-result
      cpuCores: 2
      memoryMB: 3072
      diskGi: 20
```

另通过 `SBGW_E2B_API_KEY` 提供该 E2B 服务的 API key；这是 provider key，与 Grasp 调用 gateway 的 key 不同。

### 模板、镜像与名称

| 名称 | 从哪里来 | 用途 |
| --- | --- | --- |
| OCI 镜像 | 仓库的 sandbox Dockerfile 构建，固定为 `仓库/镜像@sha256:摘要` | E2B 模板构建的输入，包含系统环境、CLI 和 bootstrap |
| E2B 模板 | `prepare-template.py` 调用 E2B SDK 构建并验证 | 创建 guest 的准备好环境，CPU/内存在构建时指定 |
| `templateID` | E2B 构建返回 | gateway 真正提交给 E2B API 的模板标识 |
| `standard` | 你给网关取的模板名称，构建命令 `--name standard` | `templates` 的键，不是镜像仓库名；可换成任何符合规则的名称 |
| 构建 `--alias` | 你给 E2B 构建取的版本名 | 构建管理用途；部署配置引用构建返回的 `templateID` |

运行过程：**Grasp 不覆盖环境 → gateway 选择默认模板 → 用该条 templateID 创建沙箱，并采用该条资源规格**。单模板自动选择；多模板设置 `e2b.defaultTemplate`。通过 Grasp 命名连接的 `profile: standard` 可以选择指定模板，E2B 模板名自动作为 profile 发布，不再维护第二份映射。

统一创建 API 仍可接受 `image` 作为显式覆盖：Docker/K8s 是 OCI 镜像，E2B 是模板名称。普通 Grasp 配置无需填写它，也无需与 gateway 重复保持三个名称一致。切换模板时，未覆盖的资源取自新模板，显式覆盖不匹配则在创建前返回错误。

### E2B 字段与默认值

| `e2b` 字段 | 环境变量 | 默认值 / 要求 | 含义 |
| --- | --- | --- | --- |
| `dialect` | `SBGW_E2B_DIALECT` | 空 | 空为标准 E2B / Embed；腾讯云 Agent Sandbox 填 `tencent-ags`，模板用 `prepare-ags-template.py` 准备，见 E2B 部署指南 |
| `apiURL` | `SBGW_E2B_API_URL` | 必填，无默认 | 你的 E2B 控制 API；自建填写自建地址，云服务填写 `https://api.e2b.app` |
| `sandboxURL` | `SBGW_E2B_SANDBOX_URL` | 空 | 自建沙箱代理来源；留空使用 provider 返回的每个沙箱域名，返回为空则报错 |
| `apiKey` | `SBGW_E2B_API_KEY` | 必填 | E2B API key，建议仅环境变量 |
| `bootTimeoutSeconds` | `SBGW_E2B_BOOT_TIMEOUT_SEC` | `600` | guest 启动及私有连接准备期限 |
| `leaseSeconds` | `SBGW_E2B_LEASE_SEC` | `3600` | 请求的 provider 租约，至少 `30` |
| `renewIntervalSeconds` | `SBGW_E2B_RENEW_INTERVAL_SEC` | `300` | 必须大于 0 且小于租约一半 |
| `autoPause` | `SBGW_E2B_AUTO_PAUSE` | `true` | 新 guest 到期自动暂停；显式删除仍销毁 |
| `templates` | — | 必填，无默认模板 | `名称 → {templateID,cpuCores,memoryMB,diskGi}` |
| `defaultTemplate` | — | 单模板自动选择，多模板必填 | 必须是 `templates` 中的名称 |

CPU 为正整数核数，内存为 MiB，`diskGi` 是构建探针验证的最低初始可用工作区，不是动态扩容或磁盘配额。规格直接复制构建输出的 `gatewayTemplates`，无需再写 Docker/K8s 风格的资源默认值或上限。

自建配置直接填写 `apiURL` 与 `sandboxURL`；它们分别用于 E2B 控制请求和沙箱私有流量。Grasp 的网页入口由 `public_advertise` 设置，沙箱回连 Grasp 使用 `mcp_advertise`，与这两个 provider 地址用途不同。完整构建和 Compose 环境变量见 [E2B 部署指南](sandbox-gateway/deploy/e2b/README.md)。

## 沙箱内部配置

下面是箱内程序的默认值，Grasp 创建沙箱时可能注入覆盖值。完整列表与用途见 [sandbox/README.md 的环境变量](sandbox-gateway/sandbox/README.md#环境变量)。不要把箱内变量与 Grasp / gateway 进程的环境变量混用。

| 箱内变量 | 独立运行时默认值 | Grasp 管理沙箱时的来源 / 用途 |
| --- | --- | --- |
| `GRASP_RUNNER_GATEWAY` | 无，启动必填 | 本池唯一 WSS 登记地址，由 Gateway 指定 |
| `GRASP_RUNNER_POOL` | 无，启动必填 | 当前资源池 ID |
| `GRASP_RUNNER_INSTANCE` | 无，启动必填 | 池内实例 ID |
| `GRASP_RUNNER_KEY` | 无，启动必填 | Gateway 为该分配签发的凭据，不能用作池密钥或工具令牌 |
| `GRASP_RUNNER_GENERATION` | 无，启动必填 | 当前启动代次，重连沿用同一代次 |
| `GRASP_RUNNER_CA` | 空 | 登记入口私有 CA 的 Base64 编码 PEM 证书 |
| `GRASP_RUNTIME_URL` | 无，启动必填 | 本池 Gateway 提供带清单摘要的引导地址 |
| `SANDBOX_INJECT_HEADERS` | 无，启动必填 | Gateway 签发的本次引导 Bearer 凭据，进入 Runtime 前清除 |
| `WORKSPACE_DIR` | `/root/workspace` | 沙箱内的代码目录；与 Grasp 的 `sandbox.work_dir` 不同 |
| `ROOT_PASSWORD` | `toor` | Grasp 为沙箱注入密码；不要按独立脚本默认值推断平台沙箱密码 |
| `SSH_KEY` | 空 | 可选 SSH 公钥 |
| `AGENT_PROVIDER` | `cursor` | Grasp 按所选编码工具设置，与 gateway `driver` 无关 |
| `ACP_BRIDGE_PASSWORD` | 空 | Grasp 创建时注入会话鉴权口令 |
| `SKIP_INNER_DOCKER` | 按 `0` 处理，启动内层 Docker | 设置 `1` 时跳过内层 dockerd |
| `INNER_DOCKER_STORAGE_DRIVER` | `vfs` | 内层 Docker 存储驱动 |

模型 API key、工具登录文件、Git Token 和 SSH 私钥在平台「凭据」中管理。Git 凭据由仓库绑定，模型凭据由具名模型配置选择；它们不属于这份平台部署配置。

镜像负责系统依赖与原始 `grasp-bootstrap.sh`，运行逻辑由 Grasp 发布的 runtime bundle 提供。热更新不会重跑首次启动中的凭据、clone、dockerd、code-server 初始化；详见 [镜像与运行时包](sandbox-gateway/sandbox/README.md#镜像与运行时包)。

## 配置不生效时检查什么

| 现象 | 检查项 |
| --- | --- |
| 改了 YAML 内存仍不生效 | 先检查环境变量，再看设置页的数据库覆盖；改回 `0` 跟随网关 |
| gateway 启动报配置错误 | 检查 `driver`、文件是否存在、是否混入其他后端字段或未知变量；按独立示例重写 |
| E2B 模板规格不匹配 | 清除 Grasp 镜像/内存覆盖；需要覆盖时必须匹配选中模板 |
| 多模板不知选哪个 | 填 `e2b.defaultTemplate`，或在 Grasp 命名连接中选 `profile` |
| `.env` 改了容器没变化 | 确认 Compose 传入该变量，并重新创建容器 |
| 创建成功但 runtime / MCP 失败 | 启动包检查本池 Gateway 的 8091，工具调用检查独立的 `mcp_advertise` |

默认值依据 [Grasp 配置](cmd/grasp/config/config.go)、[gateway 配置](sandbox-gateway/gateway/internal/config/config.go) 与 [后端字段定义](sandbox-gateway/gateway/internal/config/types.go)。完整 Grasp 环境变量表由生成器维护。
