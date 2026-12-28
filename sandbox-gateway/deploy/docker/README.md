# Docker 部署

本指南使用根目录的 [compose.release.yaml](../../../compose.release.yaml)，在同一台 Linux 主机运行 Grasp 与 Docker 驱动的 Gateway。沙箱由 Gateway 在宿主 Docker daemon 上创建。标准发布镜像与 runtime bundle 使用 Linux amd64/x86-64；定制架构需提供匹配的镜像和运行时包。

本地体验见[快速开始](../../../docs/content/guide/quick-start.md)。下文补齐共享或生产部署的配置、网络、持久化和验收步骤。其他驱动参见 [Kubernetes 指南](../k8s/README.md)与 [E2B 指南](../e2b/README.md)，不要把不同驱动的网络选项混用。

本指南对应当前源码的新配置，Grasp / Gateway 必须使用包含本次配置变更的镜像；下方发布 tag 仅作位置示例，部署时替换为对应构建。字段和默认值见[配置总览](../../../CONFIGURATION.md)，gateway YAML 见 [Docker 独立示例](../../gateway/config.docker.example.yaml)。

## 前提与拓扑

> 首次启动请使用空的 PostgreSQL 数据目录、独立的 S3 前缀和专用沙箱资源。Compose 自动初始化两个数据库。

- 安装 Git、Docker Engine、Compose v2；部署账号能访问 Docker socket。准备域名、TLS 反向代理及有足够空间的持久磁盘。
- Server 在 8080 提供网页和 API。Gateway 在 18443 接收本池 Runner 的 WSS 登记。
- Gateway 挂载 `/var/run/docker.sock`，沙箱支持 privileged / DinD。主机应专用于受信任的工作负载；Docker socket 权限等同宿主管理权限。
- Gateway 管理 Docker 资源。沙箱内 Runner 通过 WSS 连接本池 Gateway，提供终端、IDE、应用预览和远程桌面。沙箱无需发布宿主机端口。

## 1. 准备独立配置

在仓库根执行，真实配置保存在仓库外：

```bash
grasp_deploy_dir="$HOME/.config/grasp-deploy"
install -d -m 700 "$grasp_deploy_dir"
cp sandbox-gateway/deploy/docker/compose.production.example.yaml \
  "$grasp_deploy_dir/compose.production.yaml"
umask 077
```

首次安装生成一个 Gateway key 和一个固定的加密主密钥。

```bash
openssl rand -hex 32       # GRASP_GATEWAY_SECRET
openssl rand -base64 32    # GRASP_SECRETS_KEY，32 字节密钥的 base64 表示
```

在 `$grasp_deploy_dir/production.env` 写入以下内容，替换所有占位值。三个镜像应使用同一次经过验收的发布，生产固定到实际 digest；下列 tag 是示例，不代表自动升级到最新版本。

```dotenv
GRASP_IMAGE=ghcr.io/cocofhu/grasp:5.2.0
SANDBOX_GATEWAY_IMAGE=ghcr.io/cocofhu/sandbox-gateway:5.2.0
SANDBOX_IMAGE=ghcr.io/cocofhu/universal-sandbox:5.2.0
GRASP_PORT=8080
SBGW_RUNNER_PORT=18443
GRASP_GATEWAY_SECRET=REPLACE_WITH_GENERATED_GATEWAY_SECRET
GRASP_STORAGE_S3_BUCKET=grasp
GRASP_STORAGE_S3_ACCESS_KEY_ID=REPLACE_WITH_ACCESS_KEY
GRASP_STORAGE_S3_SECRET_ACCESS_KEY=REPLACE_WITH_SECRET_KEY
GRASP_STORAGE_S3_REGION=us-east-1
GRASP_SECRETS_KEY=REPLACE_WITH_GENERATED_BASE64_KEY
GRASP_PUBLIC_ADVERTISE=https://grasp.example.com
GRASP_TRUSTED_PROXIES=127.0.0.1,::1
GRASP_MCP_LISTEN=:8094
GRASP_MCP_ADVERTISE=http://10.20.30.10:8094
```

提前创建 S3 桶。将名为 `sandbox` 和 `gateway` 的 SSH 私钥放在 `.localdata/secrets/`，供各控制器只读挂载。多个控制器使用同一组密钥。

限制部署环境文件的读取权限。

```bash
chmod 600 "$grasp_deploy_dir/production.env"
```

`--env-file` 为 Compose 提供变量。基础文件为 Gateway 和 Grasp 注入同一密钥，生产覆盖文件传入公开地址、回连地址和受信任代理。检查当前 shell 的同名环境变量，避免覆盖部署文件。

`SANDBOX_IMAGE` 通过 `SBGW_DOCKER_IMAGE` 只传给 Gateway，Grasp 默认省略镜像和资源覆盖。默认不限制 CPU 与内存（不加 `--cpus`/`--memory`，沙箱共享宿主资源）；需要限制时挂载 Docker gateway YAML，在 `docker.resources.default/max` 中配置。Grasp 设置页内存覆盖为 `0` 才会跟随网关；已有保存值不会自动清除。

## 2. 配置网络与入口

| 配置/方向 | 必须满足 |
|---|---|
| `GRASP_PUBLIC_ADVERTISE` | 浏览器能访问的 Grasp 基址，含实际协议和非默认端口，不带 `/api` 后缀 |
| `GRASP_TRUSTED_PROXIES` | 反向代理部署时必须配置实际连接 Grasp 的代理 IP 或专用网段，多个值用逗号分隔。示例适用于通过回环地址连接 Grasp 的代理 |
| `GRASP_MCP_LISTEN`、`GRASP_MCP_ADVERTISE` | 独立 HTTP 监听与 Runner 可达的受限源地址。跨信任边界时单独配置 HTTPS 代理。 |
| Server → Gateway | `http://127.0.0.1:8090` |
| Runner → Gateway | `wss://host.docker.internal:18443/runner`，端口由 `SBGW_RUNNER_PORT` 指定 |
| Runner → Server | `http://10.20.30.10:8094`，按轮鉴权的独立工具入口，仅供平台 MCP、产物和授权引用使用 |
| 沙箱 → Gateway | `http://host.docker.internal:8091/bootstrap/…`，凭短授权下载启动包 |
| Gateway → Server | `http://127.0.0.1:8092`，读取本次启动包 |
| sandbox → 内网/外网 | 容器 DNS、Docker 网络路由、宿主 FORWARD/NAT、防火墙和目标服务 ACL 都允许对应连接 |

`10.20.30.10` 只是示例，替换为沙箱可达的宿主内网地址或受控回连代理地址。容器内 `127.0.0.1` 指向容器自身；宿主 `curl` 成功不能证明沙箱连通。Docker 没有 E2B 的 `ALLOW_SANDBOX_INTERNAL_CIDRS`，内网访问应检查 Docker daemon/DNS、路由、防火墙与 VPN 的转发规则。自定义 Docker network 要先创建，并在 override 中给 gateway 设置 `SBGW_DOCKER_NETWORK`。

`SBGW_BOOTSTRAP_URL` 指向本池下载入口。跨主机时使用 HTTPS，仅将 `/bootstrap/` 转发到 Gateway 的 8091 端口。限制 Server 的 8092 端口和 Gateway 的 8090 控制端口仅供内部访问。

反向代理对用户提供 HTTPS，转发到 Grasp 的 8080，保留原始 Host（含端口，例如 nginx `proxy_set_header Host $http_host`）和 WebSocket Upgrade，按长连接配置超时。所有 Grasp UI/API/终端/IDE/预览路径应正确转发；预览走 `/preview/...`，不需要单独预览域名。面向 Runner 的代理只转发到 8094，不得共享 8080 的业务路由。限制 Runner 到平台的出站网络，只开放本池 Gateway 和这一个受限入口。

代理需按自身的信任边界设置真实客户端 IP 头，以便 Grasp 按客户端分别计算登录额度。修改后重新创建 Grasp 容器，使环境变量生效。

使用 host 网络时，Grasp 监听宿主端口。宿主防火墙应只允许边缘代理访问用户入口 8080，拒绝沙箱网络访问该端口。对用户只开放 HTTPS，不要为排障公开 Docker socket、Gateway、CDP 或 noVNC。

## 3. 校验、拉取与启动

在仓库根使用 Bash 数组保存完整的 Compose 参数，后续命令使用同一项目名、配置文件和数据路径：

Compose 在本机 `127.0.0.1:15432` 启动 PostgreSQL 16，为 Grasp 与 Gateway 分别建库。初始化只在空数据目录执行。请保留原始的 `postgres.env`。

```bash
bash deploy/postgres/credentials.sh "$grasp_deploy_dir/postgres.env"
grasp_compose=(docker compose --project-name grasp \
  --env-file "$grasp_deploy_dir/production.env" --env-file "$grasp_deploy_dir/postgres.env" \
  -f compose.release.yaml -f "$grasp_deploy_dir/compose.production.yaml")
"${grasp_compose[@]}" config --quiet
bash scripts/runner-tls.sh .localdata/runner-tls
"${grasp_compose[@]}" pull
# 预热沙箱镜像；改为 production.env 中实际选择的 tag 或 digest。
docker pull ghcr.io/cocofhu/universal-sandbox:5.2.0
"${grasp_compose[@]}" up -d
"${grasp_compose[@]}" ps
curl --fail --silent http://127.0.0.1:8080/api/health
"${grasp_compose[@]}" exec -T gateway curl -q -fsS --noproxy '*' http://127.0.0.1:8090/readyz
```

服务就绪后，运行 `"${grasp_compose[@]}" exec -T grasp /app/grasp-server setup-code`。在网页输入安装码、用户名和密码创建首位管理员。

如改过端口，替换最后两个地址。`pull` 只拉 Compose 服务镜像，沙箱镜像可预拉或首次创建时按需拉取。已有栈须沿用原项目名，避免同时启动两套服务抢占端口和数据。

Compose 按 `-f` 顺序合并，所有相对路径相对于第一个文件，因此数据仍在仓库根 `.localdata`。规则见 [Docker 官方说明](https://docs.docker.com/compose/how-tos/multiple-compose-files/merge/)。`config --quiet` 校验但不打印展开后的密钥。此生产流程直接调用 Compose；后续不要改用未携带这个 override 的 `./start.sh` 命令管理它。

## 4. 验收与排障

请使用自带 curl 的配套 Gateway 镜像。Compose 通过 `/readyz` 检查网关能否接收新工作。排空期间该端点返回 503，`/healthz` 仍返回 200。还需在 Grasp 登录，配置工作区模型/Git 凭据，创建一个测试会话，验证沙箱启动、终端命令、文件保留、真实 Agent/MCP 往返、IDE HTTP/WebSocket、注册应用预览及 noVNC。由 Gateway 注入 `GRASP_RUNTIME_URL` 和有作用域的下载鉴权；直接向 gateway 发一个只有 `AGENT_PROVIDER` 的 create 请求无法启动当前环境镜像。

从该沙箱的 Grasp 终端检查目标 DNS 和 HTTP 响应，例如（替换示例目标）：

```bash
getent hosts git.internal.example.com
curl --connect-timeout 5 --max-time 15 -I https://git.internal.example.com
```

| 现象 | 检查位置 |
|---|---|
| Gateway | `GRASP_GATEWAY_SECRET`, `SBGW_RUNNER_PORT`, `tls.crt` |
| 容器反复退出 / bootstrap 下载失败 | Gateway 日志、沙箱日志、沙箱到 `SBGW_BOOTSTRAP_URL` 的 DNS/路由/TLS；不要打印含 token 的完整环境 |
| Git/模型回连超时 | 在沙箱内检查目标；再核对宿主转发、Docker DNS、代理和目标 ACL |
| UI 正常，终端/IDE/noVNC 断开 | 反向代理的 WebSocket/超时和 Host；控制地址和 Runner 的登记状态 |
| 预览空白 | 沙箱内可通过 `127.0.0.1` 访问应用、端口已注册、路径代理下使用相对 URL；Vite HMR 单独验收 |

## 5. 持久化、升级与恢复

| 内容 | release Compose 默认位置 |
|---|---|
| Grasp 和 Gateway 数据库 | `.localdata/postgres/`，分别使用 `grasp` 和 `grasp_gateway` |
| 应用文件 | S3 安装前缀。脚本启动的 MinIO 使用 `.localdata/object-store/` |
| 数据库凭据 | 仓库外的 `postgres.env`，脚本启动时位于 `.localdata/` |
| Gateway 密钥、固定加密主密钥和部署参数 | 仓库外 `production.env` 及 override；`start.sh` 部署则还包括原 `.env` |
| 沙箱内未提交文件 | 默认在沙箱容器可写层，**不在上述 `.localdata` 中** |

备份前暂停新任务和写入，成套备份数据库、S3 安装前缀、SSH 私钥、主密钥和部署配置。可分别对两个数据库执行 `pg_dump`，并保存原始 `postgres.env`。恢复时使用原有 `GRASP_SECRETS_KEY`。

沙箱文件另行通过 Git、文件下载或已配置的备份导出。Docker 驱动的 Stop 保留容器文件层，Destroy/重装可能移除它；Grasp 的停止/回收流程可能调用 Destroy，不能将 UI 停止当成备份。删除 `.localdata` 也不会自动清理所有 gateway 创建的沙箱。

升级前保存可恢复备份及三张镜像的旧 digest。更新配置后执行同一组 `pull` / `up -d`；新增环境变量需重建容器，`docker compose restart` 不会加载新环境。引入新 runtime 时先升级 Grasp 服务端，再切换新的沙箱环境镜像；仅 runtime 逻辑变化通常只发布服务端，见[镜像与运行时契约](../../sandbox/README.md)。

恢复时先还原同一备份集的数据与原加密密钥，再启动匹配版本、核对 Gateway 清单和沙箱实际状态。数据库有 schema 变化时不能只降镜像 tag；回滚应同时恢复兼容的数据备份。保留原部署目录、网关绑定和容器清单，完成上述产品验收后再恢复流量。
