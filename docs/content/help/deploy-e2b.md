---
title: 用 E2B 部署
navTitle: E2B 部署
description: 从固定摘要镜像构建 E2B 模板，配置 Gateway 控制地址和 Runner 登记，验证内网访问、沙箱暂停和恢复。
section: deploy
order: 18
keywords: [E2B, Embed, AGS, 腾讯云, 模板, prepare-template, templateID, compose.e2b.yaml, 暂停, 恢复, 快照, ALLOW_SANDBOX_INTERNAL_CIDRS, 部署]
---

![构建 E2B 模板，分别配置启动包下载和 Runner 登记入口。通过会话验证暂停和恢复。](/assets/help/video/deploy-e2b-zh.mp4)

E2B 驱动支持 E2B Cloud、自托管 E2B / Embed 和[腾讯云 Agent Sandbox](/help/deploy-ags/)。E2B 支持保留内存状态的暂停与恢复。自动空闲回收仅对 E2B 生效。部署后请在目标服务上逐项验收。

## 部署边界 {#boundary}

- Linux amd64 宿主机，模板与宿主机架构保持一致。
- Compose 示例使用 host 网络。Server 通过 `http://127.0.0.1:8090` 访问 Gateway。
- 将 `/runner` 的 WebSocket 升级转发到本池 Gateway 的 8093 端口，保留鉴权和身份请求头。每个沙箱的 Runner 仅维持一条出站连接。
- E2B 凭据只交给 Gateway。用户通过 Grasp 访问沙箱，控制端口仅供 Server 访问，无需映射沙箱端口。
- `SBGW_BOOTSTRAP_URL` 指向本池下载入口。跨主机时使用 HTTPS，仅将 `/bootstrap/` 转发到 Gateway 的 8091 端口。限制 Server 的 8092 端口和 Gateway 的 8090 控制端口仅供内部访问。
- 将 `GRASP_MCP_ADVERTISE` 指向 Runner 可达的独立 HTTPS 源地址。该域名仅转发至 `GRASP_MCP_LISTEN`（127.0.0.1:8094）。网页、嵌入和启动包交付使用各自的监听。

## 1. 从固定镜像构建模板 {#template}

模板基于 Grasp 环境 OCI 镜像构建，须使用 `@sha256:` 不可变摘要固定版本。模板仅包含系统包、Agent CLI、SSH、code-server、Chromium 与引导程序；Grasp 运行时逻辑在创建沙箱时由服务端动态下发，升级运行时逻辑无需重建模板。

在仓库根目录执行构建命令。API Key 仅通过环境变量传入，不要写入命令行参数或输出文件；自托管 E2B 另需设置 `E2B_API_URL` 与 `E2B_SANDBOX_URL`：

```bash
python3 -m venv /tmp/grasp-e2b-builder
/tmp/grasp-e2b-builder/bin/python -m pip install -r sandbox-gateway/deploy/e2b/requirements-build.txt
/tmp/grasp-e2b-builder/bin/python sandbox-gateway/deploy/e2b/prepare-template.py \
  --image "${SANDBOX_OCI_IMAGE:?Set an immutable OCI image with sha256 digest}" \
  --alias grasp-production-v1 \
  --name standard \
  --cpu-count 2 \
  --memory-mb 3072 \
  --minimum-workspace-gib 20 \
  --output /tmp/grasp-e2b-template.json
```

| 参数 | 含义 |
| --- | --- |
| `--image` | 固定摘要的不可变 OCI 镜像引用 |
| `--alias` | E2B 构建管理别名；每次构建使用新版本号，避免覆盖其他部署引用 |
| `--name` | 网关 YAML 中的模板名称，对应 `sandbox.pools[]` 里的 `profile` |
| `--minimum-workspace-gib` | 创建时 `/root/workspace` 必须满足的最低可用空间（并非磁盘硬配额） |

构建完成后，脚本会基于返回的 `templateID` 拉起一个禁用公网出入站、300 秒后自动销毁的**探针沙箱**，校验 CPU、内存、引导程序摘要、`IMAGE_LEVEL`、各编码工具 CLI 与实际可用空间，校验完毕自动销毁。成功结果中包含可直接复用的 `gatewayTemplates` 片段；如仅需校验参数计划，可附加 `--dry-run`。

如需使用桌面镜像，请以桌面版镜像摘要附加 `--desktop` 另行构建模板（至少 `4` CPU、`8192` MiB 内存、`30` GiB 空间），并在 `sandbox.pools[]` 中通过 `profile: desktop` 指定。

腾讯云 Agent Sandbox（AGS）不走上述模板构建流程，而是将镜像发布为沙箱工具，详见[接入腾讯云 Agent Sandbox](/help/deploy-ags/)。

## 2. 配置并启动 {#start}

将生成的 `gatewayTemplates` 写入网关 YAML 的 `e2b.templates`：

```yaml
driver: e2b
e2b:
  apiURL: https://api.e2b.example.com
  sandboxURL: https://sandbox.e2b.example.com
  templates:
    standard:
      templateID: replace-with-resolved-template-id
      cpuCores: 2
      memoryMB: 3072
      diskGi: 20
```

| 字段 | 自托管 E2B / Embed | E2B Cloud |
| --- | --- | --- |
| `e2b.apiURL` | 自托管控制面 API 地址 | 显式填写 `https://api.e2b.app` |
| `e2b.sandboxURL` | 自托管沙箱流量代理地址 | 通常留空 |
| `e2b.apiKey` | 自托管服务签发的 Key | E2B Cloud 签发的 Key |

仅配置一份模板时自动作为默认模板，配置多份时须指定 `defaultTemplate`。Grasp 侧不配置 `image`，并保持 `sandbox_memory_mb: 0`，实际资源由所选模板决定。

在代码仓库外创建权限受控的环境文件（例如 `/absolute/private/grasp-e2b.env`）：

```dotenv
GRASP_CONFIG=/absolute/private/grasp.yaml
E2B_GATEWAY_CONFIG=/absolute/private/gateway.e2b.yaml
E2B_API_KEY=replace-with-provider-key
SBGW_REDIS_URL=redis://redis.example.internal:6379/0
SBGW_STATE_KEY=replace-with-base64-encoded-32-byte-key
GRASP_GATEWAY_SECRET=replace-with-random-32-byte-secret
SBGW_RUNNER_URL=wss://pool.example.com/runner
SBGW_BOOTSTRAP_URL=https://pool.example.com
GRASP_STORAGE_S3_BUCKET=grasp
GRASP_STORAGE_S3_ACCESS_KEY_ID=REPLACE_WITH_ACCESS_KEY
GRASP_STORAGE_S3_SECRET_ACCESS_KEY=REPLACE_WITH_SECRET_KEY
GRASP_STORAGE_S3_REGION=us-east-1
GRASP_SSH_SECRETS_DIR=/absolute/private/ssh
GRASP_SECRETS_KEY=replace-with-stable-encryption-key
GRASP_PUBLIC_ADVERTISE=https://grasp.example.com
GRASP_MCP_LISTEN=127.0.0.1:8094
GRASP_MCP_ADVERTISE=https://grasp-callback.example.com
```

先准备一个网关可访问的 Redis 实例。为每个资源池运行一次 `openssl rand -base64 32`，生成独立的 `SBGW_STATE_KEY` 并单独备份。如需多副本，按[网关配置](gateway.md#replicas)设置各副本的私有控制地址。更换副本时沿用这把密钥、Redis 地址和 PostgreSQL 数据库。Compose 会为网关注入 `SBGW_DB_DSN`，单独部署时需自行设置。

同机双副本可在环境文件设置 `SBGW_REPLICA_ID=a` 和 `SBGW_REPLICA_ORIGINS=a=https://gw-a.internal.example.com,b=https://gw-b.internal.example.com`。给下面所有 Compose 命令加上 `--profile replicas`，启用 ID 为 `b` 的 `gateway-b`。私有 HTTPS 源分别指向 8090、8190。将同一池的 `control_url` 指向两者前的私有负载均衡器，关闭自动重试，保留鉴权和升级头。把下载和 Runner 入口分别转发到 8091、8191 和 8093、8193。自托管时，两副本共用 `E2B_API_URL` 控制源和 `E2B_SANDBOX_URL` 私有流量代理。

提前创建 S3 桶。将名为 `sandbox` 和 `gateway` 的 SSH 私钥放在 `GRASP_SSH_SECRETS_DIR`，供各控制器只读挂载。多个控制器使用同一组密钥。

注意区分两把密钥：`E2B_API_KEY` 用于网关调用 E2B 接口，`GRASP_GATEWAY_SECRET` 用于 Grasp 与网关之间的内部鉴权，切勿混用。

Compose 使用 `e2b-postgres` 卷保存两个 PostgreSQL 数据库。请备份两个库并单独保管 `postgres.env`。

```bash
bash deploy/postgres/credentials.sh /absolute/private/postgres.env
docker compose --env-file /absolute/private/grasp-e2b.env --env-file /absolute/private/postgres.env -f compose.e2b.yaml config --quiet
docker compose --env-file /absolute/private/grasp-e2b.env --env-file /absolute/private/postgres.env -f compose.e2b.yaml up -d --build
docker compose --env-file /absolute/private/grasp-e2b.env --env-file /absolute/private/postgres.env -f compose.e2b.yaml exec -T gateway curl -q -fsS --noproxy '*' http://127.0.0.1:8090/readyz
```

Grasp 就绪后，使用同一环境文件签发安装码，并在网页创建首位管理员：

```bash
docker compose --env-file /absolute/private/grasp-e2b.env --env-file /absolute/private/postgres.env -f compose.e2b.yaml exec -T server /app/grasp-server setup-code
```

健康检查验证 Gateway 本机控制端口的就绪状态。请另外创建项目并打开终端，确认 Runner 登记并能收发数据。

## 3. 内网访问 {#internal-network}

沙箱实例的出站规则独立于宿主机：宿主机能连通内网 Git、模型服务或 Grasp 回连入口，并不代表沙箱实例能连通。E2B 默认拦截 `10.0.0.0/8`、`172.16.0.0/12` 与 `192.168.0.0/16` 私有网段。

在支持的自托管版本中，可在 **E2B orchestrator 进程环境**中配置放行例外（该配置不属于网关 YAML、Grasp 配置或沙箱内部环境变量）：

```yaml
services:
  orchestrator:
    environment:
      ALLOW_SANDBOX_INTERNAL_CIDRS: "10.20.30.10/32,10.20.30.11/32"
```

- 放行规则对节点上全部沙箱生效，建议为每个目标服务配置精确 `/32` 并保留已有条目；如使用内网 DNS，须一并放行 DNS 服务器地址。
- 修改后需重建 orchestrator 容器（`docker compose up -d --no-deps orchestrator`），仅执行 `restart` 不会加载新环境变量；请安排维护窗口操作。
- 请在**沙箱实例内部**用 `getent` 与 `curl` 验证连通性，以目标服务的真实 HTTP 或 TLS 响应为准。
- E2B Cloud 的网络策略由服务商托管，不支持该配置方式。

## 4. 暂停、恢复与回收 {#lifecycle}

- 自动空闲回收与手动「停止环境」复用同一保存路径，`sandbox.idle_ttl_minutes`（默认 `360`）仅对 E2B 生效。
- `sandbox_backup.keep: 1` 时采用原生内存暂停，恢复时重连原沙箱实例；`keep > 1` 时创建具名内存快照并保留最近 `N` 份。
- 模型回合结束 10 分钟后，Grasp 会在沙箱实例内部清理页面缓存并整理内存，将空闲内存归还宿主机，且不停止实例。
- 恢复后 Runner 会重新连接本池 Gateway。请重新打开已断开的终端和预览，重试请求前先核对会话记录。
- 网关将沙箱恢复凭据加密后写入 PostgreSQL。恢复数据库时需要原来的 `SBGW_STATE_KEY`。

更多生命周期细节见[沙箱生命周期](/help/sandbox-lifecycle/)。

## 5. 部署验证 {#verify}

模板探针无法替代完整业务链路验证。请在目标 E2B 服务商上通过 Grasp 创建会话并逐项验证：

- 沙箱创建成功，暂停并恢复后仍接入原沙箱实例；
- SSH、文件读写及 Agent 与 MCP 往返调用正常；
- 浏览器 IDE、应用预览、CDP 与 noVNC 均可用。

仅在服务商控制台看到实例状态为 `running` 不等同于验证通过。

## 腾讯云 Agent Sandbox（AGS） {#ags}

AGS 提供 E2B 兼容接口，直接复用同一 E2B 网关驱动，仅需在网关 YAML 中配置 `e2b.dialect: tencent-ags`。模板对应 AGS 沙箱工具：先通过 `ags.Dockerfile` 为环境镜像集成 `envd`，再使用 `prepare-ags-template.py` 预热镜像、创建沙箱工具并完成探针校验。AGS 磁盘最大 `20 GiB`（`diskGi` 上限为 `19`），桌面模板的工作区最低要求为 `10 GiB`。

镜像仓库、CAM 角色权限、发布工具、网关配置与排障的完整步骤见[接入腾讯云 Agent Sandbox](/help/deploy-ags/)。

完整操作说明见仓库中的 [E2B 部署指南](https://github.com/cocofhu/grasp/blob/main/sandbox-gateway/deploy/e2b/README.md)。
