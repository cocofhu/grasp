---
title: 用 Docker 部署
navTitle: Docker 部署
description: 在一台 Linux 主机上用 Compose 运行 Grasp 和 Docker 驱动网关，完成配置、启动、网络和验收。
section: deploy
order: 16
keywords: [Docker, Compose, compose.release.yaml, docker.sock, DinD, host 网络, 部署, 网关, production.env]
---

![动画：在仓库外写好 production.env，用同一组 Compose 参数校验、拉取并启动，健康检查通过；Grasp 与 Docker 网关同机 host 网络，网关经 docker.sock 创建沙箱容器；最后逐项验收终端、文件、Agent 往返、IDE、预览和 noVNC。](/assets/help/video/deploy-docker-zh.mp4)

Docker 驱动适合单台 Linux 主机：Grasp 和网关同机运行，沙箱是宿主 Docker 上的容器。只想本地体验时用[快速开始](/guide/quick-start/)即可，下面是共享或生产部署的完整步骤。

## 部署前确认 {#before}

- Linux amd64 主机，装好 Git、Docker Engine 和 Compose v2，部署账号能访问 Docker socket。
- 一个域名、TLS 反向代理，以及空间足够的持久磁盘。
- Grasp 和网关使用 `network_mode: host`，默认端口 8080 和 8899 不能被占用。
- 网关挂载 `/var/run/docker.sock`，沙箱以 privileged 运行并支持 Docker in Docker。Docker socket 权限等同宿主管理员，这台主机只跑受信任的工作负载。

## 1. 准备部署配置 {#config}

真实配置放在仓库外：

```bash
grasp_deploy_dir="$HOME/.config/grasp-deploy"
install -d -m 700 "$grasp_deploy_dir"
cp sandbox-gateway/deploy/docker/compose.production.example.yaml \
  "$grasp_deploy_dir/compose.production.yaml"
umask 077
```

首次安装生成网关 key 和加密主密钥。`GRASP_SECRETS_KEY` 设好后不要再换，换掉会让已保存的凭据无法解密。

```bash
openssl rand -hex 32       # SANDBOX_GATEWAY_API_KEY
openssl rand -base64 32    # GRASP_SECRETS_KEY
```

写入 `$grasp_deploy_dir/production.env`，替换所有占位值，然后 `chmod 600`：

```dotenv
GRASP_IMAGE=ghcr.io/cocofhu/grasp:4.0.4
SANDBOX_GATEWAY_IMAGE=ghcr.io/cocofhu/sandbox-gateway:4.0.4
SANDBOX_IMAGE=ghcr.io/cocofhu/universal-sandbox:4.0.4
GRASP_PORT=8080
GRASP_GATEWAY_PORT=8899
SANDBOX_GATEWAY_API_KEY=REPLACE_WITH_GENERATED_GATEWAY_KEY
GRASP_SECRETS_KEY=REPLACE_WITH_GENERATED_BASE64_KEY
GRASP_TRUSTED_PROXIES=127.0.0.1,::1
GRASP_PUBLIC_ADVERTISE=https://grasp.example.com
GRASP_MCP_ADVERTISE=http://10.20.30.10:8080
```

- 三个镜像用同一次验收过的发布，生产环境固定到 digest。
- `GRASP_TRUSTED_PROXIES` 填实际连接 Grasp 的反向代理 IP 或网段，示例适用于经回环地址转发的代理。不填时代理后的所有用户共用一份登录额度，见[登录限流](/help/security/#rate-limit)。
- 环境文件只是 Compose 的变量输入，不会自动进入容器。附带的 override 显式转发了上面这些变量；其他配置要加到服务的 `environment`，或挂载配置文件。
- 沙箱镜像只传给网关。默认不限制沙箱的 CPU 和内存；需要限制时在网关 YAML 的 `docker.resources.default/max` 配置，Grasp 的内存覆盖保持 `0`。

## 2. 配置网络与入口 {#network}

| 配置 | 要求 |
| --- | --- |
| `GRASP_PUBLIC_ADVERTISE` | 浏览器访问 Grasp 的地址，含协议和非默认端口 |
| `GRASP_MCP_ADVERTISE` | **沙箱内部**能访问的 Grasp 地址，用于下载运行时、MCP、模型和 Git 回连。容器里的 `127.0.0.1` 是容器自己 |
| Grasp → 网关 | 同机 `http://127.0.0.1:8899`，两端 key 一致 |
| 沙箱 → 内网 | 容器 DNS、Docker 网络路由、宿主转发和目标服务的 ACL 都要放行 |

反向代理对外提供 HTTPS，转发到 8080，保留原始 Host（含端口，例如 nginx 的 `proxy_set_header Host $http_host`）和 WebSocket Upgrade，并按长连接设置超时。预览走 `/preview/...`，不需要单独的预览域名。用宿主防火墙把 8080 限制为只接受反向代理和沙箱回连，不要公开 Docker socket、网关、CDP 或 noVNC。

## 3. 校验、拉取并启动 {#start}

在仓库根目录用同一组 Compose 参数执行全部操作：

```bash
grasp_compose=(docker compose --project-name grasp \
  --env-file "$grasp_deploy_dir/production.env" \
  -f compose.release.yaml -f "$grasp_deploy_dir/compose.production.yaml")
"${grasp_compose[@]}" config --quiet
"${grasp_compose[@]}" pull
docker pull ghcr.io/cocofhu/universal-sandbox:4.0.4
"${grasp_compose[@]}" up -d
"${grasp_compose[@]}" ps
curl --fail --silent http://127.0.0.1:8080/api/health
curl --fail --silent http://127.0.0.1:8899/healthz
```

服务就绪后签发安装码，在网页填入安装码、用户名和密码创建首位管理员：

```bash
"${grasp_compose[@]}" exec -T grasp /app/grasp-server setup-code
```

安装码 30 分钟内有效。全新实例要用空数据库、空的应用和网关数据卷。`config --quiet` 只校验，不打印展开后的密钥。数据仍在仓库根目录的 `.localdata`。之后不要再用不带这份 override 的 `./start.sh` 管理这套服务。

## 4. 验收 {#verify}

健康检查只说明进程在响应。登录 Grasp，配置模型和 Git 凭据，创建一个测试会话，逐项确认：

- 沙箱启动，终端能执行命令，文件在会话之间保留；
- Agent 与 MCP 往返成功；
- IDE 的 HTTP 和 WebSocket、注册的应用预览、noVNC 桌面都能打开。

在沙箱终端里检查内网目标，例如：

```bash
getent hosts git.internal.example.com
curl --connect-timeout 5 --max-time 15 -I https://git.internal.example.com
```

| 现象 | 先查 |
| --- | --- |
| 网关返回 401 | 两端 API key、`gateway` transport |
| 多人同时登录返回 429 | `GRASP_TRUSTED_PROXIES` 和代理设置的客户端 IP 头 |
| 容器反复退出、运行时下载失败 | 网关和沙箱日志，沙箱到 `GRASP_MCP_ADVERTISE` 的 DNS、路由和 TLS |
| UI 正常，终端、IDE 或 noVNC 断开 | 反向代理的 WebSocket、超时和 Host |
| 预览空白 | 应用监听 `0.0.0.0`、端口已登记、页面使用相对路径 |

## 数据、升级与恢复 {#data}

| 内容 | 位置 |
| --- | --- |
| Grasp 数据库（含账号） | `.localdata/db/` |
| 附件和应用数据 | `.localdata/app-data/` |
| 网关沙箱清单 | `.localdata/gateway/` |
| 密钥与部署参数 | 仓库外的 `production.env` 和 override |
| 沙箱内未提交的文件 | 沙箱容器的可写层，**不在** `.localdata` 里 |

备份时先停新任务、暂停写入，再成套备份三个数据目录和部署配置。Grasp 的停止和回收可能销毁容器，不能把界面上的停止当成备份，沙箱文件要通过 Git 或下载另行保存。升级时先保存备份和旧镜像 digest，再执行同一组 `pull` 和 `up -d`；新增环境变量要重建容器，`restart` 不会加载。存储与备份的细节见[存储与备份](/help/storage/)。

完整说明见仓库中的 [Docker 部署指南](https://github.com/cocofhu/grasp/blob/main/sandbox-gateway/deploy/docker/README.md)。
