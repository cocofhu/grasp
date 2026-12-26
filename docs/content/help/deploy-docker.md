---
title: 用 Docker 部署
navTitle: Docker 部署
description: 在单台 Linux 主机上通过 Compose 运行 Grasp 与 Docker 驱动沙箱网关，完成配置、启动、网络配置与部署验证。
section: deploy
order: 16
keywords: [Docker, Compose, compose.release.yaml, docker.sock, DinD, host 网络, 部署, 网关, production.env]
---

![生成 Gateway 证书，校验并启动 Compose 服务。沙箱内的 Runner 连到 Gateway 的 18443 端口。打开会话检查终端、文件、Agent、IDE、预览和桌面。](/assets/help/video/deploy-docker-zh.mp4)

Docker 驱动适用于单台 Linux 主机：Grasp 与沙箱网关同机运行，沙箱作为容器运行在宿主机 Docker 引擎上。如只需本机体验，请直接参考[快速开始](/guide/quick-start/)；下文为共享或生产环境的完整部署步骤。

## 部署前确认 {#before}

> 首次启动请使用空的 PostgreSQL 数据目录和专用沙箱资源。Compose 自动初始化两个数据库。参见[备份与恢复](/help/storage/#backup)。

- 一台 Linux amd64 主机，已安装 Git、Docker Engine 与 Compose v2，部署账号具备访问 Docker socket 的权限。
- 已准备域名、TLS 反向代理及容量充足的持久磁盘。
- Server 在 8080 提供网页和 API。Gateway 在 18443 接收本池 Runner 的 WSS 登记。
- 网关挂载 `/var/run/docker.sock`，沙箱以 `privileged` 权限运行以支持 Docker-in-Docker。由于 Docker socket 权限等同宿主机管理员，该主机仅应运行受信任的工作负载。

## 1. 准备部署配置 {#config}

请将真实部署配置保存在代码仓库外部：

```bash
grasp_deploy_dir="$HOME/.config/grasp-deploy"
install -d -m 700 "$grasp_deploy_dir"
cp sandbox-gateway/deploy/docker/compose.production.example.yaml \
  "$grasp_deploy_dir/compose.production.yaml"
umask 077
```

首次部署时生成网关 API Key 与凭据加密主密钥。`GRASP_SECRETS_KEY` 一经设定切勿更换，否则已保存的凭据将无法解密：

```bash
openssl rand -hex 32       # GRASP_GATEWAY_SECRET
openssl rand -base64 32    # GRASP_SECRETS_KEY
```

编写 `$grasp_deploy_dir/production.env`，替换所有占位值后执行 `chmod 600`：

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
GRASP_TRUSTED_PROXIES=127.0.0.1,::1
GRASP_PUBLIC_ADVERTISE=https://grasp.example.com
GRASP_MCP_ADVERTISE=http://10.20.30.10:8080
```

提前创建 S3 桶。将名为 `sandbox` 和 `gateway` 的 SSH 私钥放在 `.localdata/secrets/`，供各控制器只读挂载。多个控制器使用同一组密钥。

- 三个镜像应来自同一正式发布版本，生产环境建议固定至镜像 digest。
- `GRASP_TRUSTED_PROXIES` 填写实际转发至 Grasp 的反向代理 IP 或网段（示例对应回环转发代理）。若未正确配置，代理后的全部用户将共享同一登录限流配额，详见[登录限流](/help/security/#rate-limit)。
- `.env` 文件仅作为 Compose 模板变量输入，不会自动注入容器。随附的覆盖配置（`compose.production.yaml`）已显式透传上述变量；如需新增配置，请补充至服务 `environment` 或挂载配置文件。
- 沙箱镜像仅交由网关使用。默认不限制沙箱的 CPU 与内存；如需限制，请在网关 YAML 的 `docker.resources.default/max` 中配置，并保持 Grasp 的内存覆盖为 `0`。

## 2. 配置网络与入口 {#network}

| 配置 | 要求 |
| --- | --- |
| `GRASP_PUBLIC_ADVERTISE` | 浏览器访问 Grasp 的对外地址（含协议及非默认端口） |
| `GRASP_MCP_ADVERTISE` | 沙箱可达的 Grasp 回调地址，供 MCP、产物及授权引用等独立鉴权请求使用 |
| Server → Gateway | `http://127.0.0.1:8090` |
| Runner → Gateway | `wss://host.docker.internal:18443/runner`，端口由 `SBGW_RUNNER_PORT` 指定 |
| 沙箱 → Gateway | `http://host.docker.internal:8091/bootstrap/…`，凭短授权下载启动包 |
| Gateway → Server | `http://127.0.0.1:8092`，读取本次启动包 |
| 沙箱 → 内网 | 容器 DNS、Docker 网络路由、宿主机转发及目标服务 ACL 均需放行 |

反向代理对外终止 HTTPS 并转发至 `8080`，须保留原始 Host（含端口，如 Nginx 中的 `proxy_set_header Host $http_host`）、透传 WebSocket Upgrade 并调大长连接超时。应用预览通过 `/preview/...` 代理，无需额外配置预览域名。请在宿主机防火墙中限制 `8080` 仅允许反向代理与沙箱回连，切勿向公网暴露 Docker socket、沙箱网关、CDP 或 noVNC 端口。

## 3. 校验、拉取并启动 {#start}

在仓库根目录使用同一组 Compose 参数执行全部操作：

Compose 在本机 `127.0.0.1:15432` 启动 PostgreSQL 16，为 Grasp 与 Gateway 分别建库。初始化只在空数据目录执行。请保留原始的 `postgres.env`。

```bash
bash deploy/postgres/credentials.sh "$grasp_deploy_dir/postgres.env"
grasp_compose=(docker compose --project-name grasp \
  --env-file "$grasp_deploy_dir/production.env" --env-file "$grasp_deploy_dir/postgres.env" \
  -f compose.release.yaml -f "$grasp_deploy_dir/compose.production.yaml")
"${grasp_compose[@]}" config --quiet
bash scripts/runner-tls.sh .localdata/runner-tls
"${grasp_compose[@]}" pull
docker pull ghcr.io/cocofhu/universal-sandbox:5.2.0
"${grasp_compose[@]}" up -d
"${grasp_compose[@]}" ps
curl --fail --silent http://127.0.0.1:8080/api/health
"${grasp_compose[@]}" exec -T gateway curl -q -fsS --noproxy '*' http://127.0.0.1:8090/readyz
```

服务就绪后签发一次性安装码，在登录页填写安装码、用户名与密码创建首位管理员：

```bash
"${grasp_compose[@]}" exec -T grasp /app/grasp-server setup-code
```

安装码 30 分钟内有效。`config --quiet` 仅做配置校验，不会在终端打印展开后的密钥。持久数据位于仓库根目录的 `.localdata`。后续运维请勿使用不带生产覆盖配置的 `./start.sh` 管理该栈。

## 4. 部署验证 {#verify}

请使用自带 curl 的配套 Gateway 镜像。Compose 通过 `/readyz` 检查网关能否接收新工作。排空期间该端点返回 503，`/healthz` 仍返回 200。请登录 Grasp，配置模型与 Git 凭据，新建测试会话并逐项验证：

- 沙箱顺利启动，终端可正常执行命令，文件在停止并唤醒沙箱后保持完整；
- Agent 与 MCP 往返调用正常；
- 浏览器 IDE（HTTP 与 WebSocket）、已登记的应用预览与 noVNC 远程桌面均可正常打开。

在沙箱终端中校验内网目标可达性，例如：

```bash
getent hosts git.internal.example.com
curl --connect-timeout 5 --max-time 15 -I https://git.internal.example.com
```

| 现象 | 优先排查 |
| --- | --- |
| Gateway | `GRASP_GATEWAY_SECRET`, `SBGW_RUNNER_PORT`, `tls.crt` |
| 多人并发登录返回 `429` | `GRASP_TRUSTED_PROXIES` 与代理写入的客户端 IP 头 |
| 容器反复退出、运行时下载失败 | 网关与沙箱日志，以及沙箱到 `SBGW_BOOTSTRAP_URL`、Gateway 到 `SBGW_BOOTSTRAP_SOURCE` 的 DNS、路由与 TLS |
| 页面正常，终端、IDE 或 noVNC 断连 | 反向代理的 WebSocket 透传、长连接超时与 Host 透传 |
| 应用预览空白 | 沙箱内能否通过 `127.0.0.1` 访问应用、端口是否已登记、前端资源是否采用相对路径 |

## 数据、升级与恢复 {#data}

| 内容 | 位置 |
| --- | --- |
| Grasp 和 Gateway 数据库 | `.localdata/postgres/`，分别使用 `grasp` 和 `grasp_gateway` |
| 应用文件 | S3 安装前缀。脚本启动的 MinIO 使用 `.localdata/object-store/` |
| 数据库凭据 | 仓库外的 `postgres.env`，脚本启动时位于 `.localdata/` |
| 密钥与部署参数 | 仓库外的 `production.env` 与覆盖配置文件 |
| 沙箱内未提交文件 | 沙箱容器可写层，**不包含**在 `.localdata` 中 |

备份前请暂停新任务和写入，把数据库、S3 对象、SSH 私钥与部署配置一同备份，记录当前镜像摘要。停止或回收沙箱可能销毁容器，请将重要改动推送到 Git 或单独下载。部署本版时请使用新的工作目录和空的 `.localdata`，避免覆盖旧部署。修改环境变量后需重建容器，单独运行 `restart` 不会加载新值。参见[存储与备份](/help/storage/)。

完整操作说明见仓库中的 [Docker 部署指南](https://github.com/cocofhu/grasp/blob/main/sandbox-gateway/deploy/docker/README.md)。
