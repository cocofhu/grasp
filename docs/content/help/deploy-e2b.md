---
title: 用 E2B 部署
navTitle: E2B 部署
description: 从固定镜像构建 E2B 模板，配置 E2B 网关并与 Grasp 同机启动，处理内网访问、暂停恢复和验收；也适用于腾讯云 Agent Sandbox。
section: deploy
order: 18
keywords: [E2B, Embed, AGS, 腾讯云, 模板, prepare-template, templateID, compose.e2b.yaml, 暂停, 恢复, 快照, ALLOW_SANDBOX_INTERNAL_CIDRS, 部署]
---

![动画：网关 YAML 指向 E2B 并按名称登记模板；用 @sha256 固定的镜像构建模板，临时探针 guest 核对依赖和空间，再用 compose.e2b.yaml 启动；Grasp 与网关同机 host 网络，guest 端口转成宿主 loopback；最后验收创建、暂停恢复和各个连接。](/assets/help/video/deploy-e2b-zh.mp4)

E2B 驱动连接 E2B Cloud、自托管 E2B / Embed，以及腾讯云 Agent Sandbox（AGS，见[下文](#ags)）。与 Docker、Kubernetes 相比，它的沙箱可以**连内存一起暂停和恢复**，空闲回收也只对 E2B 生效。完整的真机验收针对自托管 E2B / Embed；接入 Cloud 时同样要做下面的产品验收。

## 部署边界 {#boundary}

- Linux amd64 宿主机，模板与宿主同架构。
- Grasp 和网关**必须在同一台宿主机**共享网络（`network_mode: host`）。guest 的 SSH、会话、IDE、CDP、noVNC 和应用端口都由网关转成宿主机 `127.0.0.1` 端口，不能拆到两台机器。
- E2B 的 API key 和各类 guest 访问凭据只留在网关。浏览器只经 Grasp 的 `/preview/...` 访问预览。
- guest 回连 Grasp 的入口只转发 `/mcp/`、`/sandbox-inject/` 和 `GET /embed-api/origin/<runID>`，不转发 `/api/` 或整个界面。用户访问的地址和 guest 回连的地址分开配置。
- 网关控制面只监听 loopback，不要把 E2B 管理端口、relay、CDP 或动态端口暴露到公网。

## 1. 从固定镜像构建模板 {#template}

模板来自 Grasp 的环境 OCI 镜像，必须用 `@sha256:` 固定。模板里只有系统包、Agent CLI、SSH、code-server、Chromium 和引导程序；Grasp 的运行时逻辑在创建时由服务端下发，更新逻辑不需要重建模板。

在仓库根目录执行，API key 从环境变量提供，不写进命令和结果文件。自托管还要设置 `E2B_API_URL` 和 `E2B_SANDBOX_URL`。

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
| `--image` | 不可变的 OCI 镜像引用 |
| `--alias` | E2B 构建管理用的名称，每次用新的版本号，避免改到别的部署 |
| `--name` | 网关里给这份模板起的名字，也是 Grasp 命名连接里的 `profile` |
| `--minimum-workspace-gib` | 创建时 `/root/workspace` 至少要有的可用空间，不是磁盘配额 |

构建后，工具用返回的 `templateID` 起一个禁止公网入站和出网、300 秒后自动销毁的**探针 guest**，核对 CPU、内存、引导程序摘要、`IMAGE_LEVEL`、各个 CLI 和实际可用空间，然后删除它。成功的结果里有可以直接复制的 `gatewayTemplates`。只想校验计划时加 `--dry-run`。

需要桌面镜像时，用桌面镜像的 digest 加 `--desktop` 另建一份模板（至少 4 CPU、8192 MiB、30 GiB），再在命名连接里写 `profile: desktop` 选用。

腾讯云 Agent Sandbox（AGS）不走上面的构建，改用沙箱工具，见[腾讯云 Agent Sandbox](#ags)。

## 2. 配置并启动 {#start}

把 `gatewayTemplates` 填到网关 YAML 的 `e2b.templates`：

```yaml
driver: e2b
e2b:
  apiURL: https://api.e2b.example.com
  sandboxURL: https://sandbox.e2b.example.com
  stateDir: /data/e2b
  templates:
    standard:
      templateID: replace-with-resolved-template-id
      cpuCores: 2
      memoryMB: 3072
      diskGi: 20
```

| 字段 | 自托管 E2B / Embed | E2B Cloud |
| --- | --- | --- |
| `e2b.apiURL` | 你的控制 API 地址 | 显式填 `https://api.e2b.app` |
| `e2b.sandboxURL` | 你的沙箱流量代理地址 | 通常留空 |
| `e2b.apiKey` | 自托管服务颁发的 key | 云服务的 key |

只有一份模板时它自动成为默认，多份时写 `defaultTemplate`。Grasp 不填 `image`，`sandbox_memory_mb: 0`，资源跟随所选模板。

在仓库外写一份权限受保护的环境文件，例如 `/absolute/private/grasp-e2b.env`：

```dotenv
GRASP_CONFIG=/absolute/private/grasp.yaml
E2B_GATEWAY_CONFIG=/absolute/private/gateway.e2b.yaml
E2B_API_KEY=replace-with-provider-key
SANDBOX_GATEWAY_API_KEY=replace-with-shared-gateway-key
GRASP_SECRETS_KEY=replace-with-stable-encryption-key
GRASP_PUBLIC_ADVERTISE=https://grasp.example.com
GRASP_MCP_ADVERTISE=https://grasp.example.com
```

`E2B_API_KEY` 给网关调用 E2B，`SANDBOX_GATEWAY_API_KEY` 是 Grasp 和网关之间共享的 key，两者不要混用。

```bash
docker compose --env-file /absolute/private/grasp-e2b.env -f compose.e2b.yaml config --quiet
docker compose --env-file /absolute/private/grasp-e2b.env -f compose.e2b.yaml up -d --build
```

Grasp 就绪后，用同一份环境文件签发安装码，在网页用它创建首位管理员：

```bash
docker compose --env-file /absolute/private/grasp-e2b.env -f compose.e2b.yaml exec -T server /app/grasp-server setup-code
```

全新部署使用空卷，网关从自己的数据库获取 E2B 资源归属。网关监听 `127.0.0.1:8899`，Grasp 默认 8080。

## 3. 内网访问 {#internal-network}

guest 的出站规则和宿主机分开：宿主机能访问内网 Git、模型服务或 Grasp 回连入口，不代表 guest 能访问。E2B 默认拦截 `10.0.0.0/8`、`172.16.0.0/12`、`192.168.0.0/16`。

支持的自托管版本可以在 **E2B 的 orchestrator 进程环境**里设置例外，它不属于网关 YAML、Grasp 配置或 guest 环境：

```yaml
services:
  orchestrator:
    environment:
      ALLOW_SANDBOX_INTERNAL_CIDRS: "10.20.30.10/32,10.20.30.11/32"
```

- 例外对节点上所有沙箱生效，用目标服务的 `/32`，并保留已有条目。用内网 DNS 时，DNS 服务器也要放行。
- 改完要重建 orchestrator 容器（`docker compose up -d --no-deps orchestrator`），`restart` 不会加载新环境；安排维护窗口。
- 在 **guest 内部**用 `getent` 和 `curl` 验证，以目标服务的 HTTP 或 TLS 响应为准。
- E2B Cloud 的网络由服务商管理，不能这样设置。

## 4. 暂停、恢复与回收 {#lifecycle}

- 空闲回收和手动「停止环境」走同一条保存流程。`sandbox.idle_ttl_minutes`（默认 360）只对 E2B 生效。
- `solo_backup.keep: 1` 时用官方暂停（含内存），恢复时连回原 guest；`keep > 1` 时创建具名内存快照，保留最近 N 个。
- 模型回合结束 10 分钟后，Grasp 会在 guest 里整理内存，把空闲内存还给主机，不停止 guest。
- 内存快照不包含网络连接：终端、模型请求和 Agent 控制连接恢复后会重建。
- 网关的数据卷保存 guest 的恢复凭据（目录 0700、文件 0600），要当作凭据备份，不要用 `docker compose down -v` 删除。

细节见[沙箱生命周期](/help/sandbox-lifecycle/)。

## 5. 验收 {#verify}

模板探针不替代运行验证。在目标 provider 上通过 Grasp 创建会话，实测：

- 创建 guest，暂停后恢复的仍是原 guest；
- SSH 与文件，Agent 与 MCP 往返；
- IDE、应用预览、CDP 和 noVNC。

只看到 provider 显示 running 不算通过。

## 腾讯云 Agent Sandbox（AGS） {#ags}

AGS 提供 E2B 兼容的接口，沿用同一个 E2B 网关驱动。启动服务、暂停恢复和验收与上文相同，区别在模板准备和网关配置。上文的「内网访问」设置只适用于自托管 E2B。

1. **准备镜像。** AGS 直接运行镜像，镜像里要有 envd。用 `sandbox-gateway/deploy/e2b/ags.Dockerfile` 在固定 digest 的环境镜像上加入腾讯修改版 envd，推到同地域的 TCR 企业版或 CCR 个人版，记下 push 输出的 digest。
2. **发布沙箱工具。** `prepare-ags-template.py` 依次预热镜像并核对 digest，创建沙箱工具，再起一个探针 guest 检查依赖、envd 版本和可用空间。腾讯云 API 密钥和 AGS API Key 都从环境变量提供。

   ```bash
   python3 -m venv /tmp/grasp-ags-builder
   /tmp/grasp-ags-builder/bin/python -m pip install -r sandbox-gateway/deploy/e2b/requirements-ags.txt
   /tmp/grasp-ags-builder/bin/python sandbox-gateway/deploy/e2b/prepare-ags-template.py \
     --image "<仓库>/<镜像>:<tag>@sha256:<digest>" \
     --registry-type enterprise \
     --role-arn "qcs::cam::uin/<主账号 UIN>:roleName/<角色名>" \
     --tool-name grasp-standard-v1 \
     --name standard --cpu-count 4 --memory-mb 8192 \
     --output /tmp/grasp-ags-template.json
   ```

3. **配置网关。** 把结果里的 `gatewayE2B` 和 `gatewayTemplates` 填进网关 YAML，`templateID` 是沙箱工具 ID：

   ```yaml
   driver: e2b
   e2b:
     dialect: tencent-ags
     apiURL: https://api.ap-guangzhou.tencentags.com
     stateDir: /data/e2b
     templates:
       standard: {templateID: sdt-xxxxxxxx, cpuCores: 4, memoryMB: 8192, diskGi: 19}
   ```

前提与限制：

- 拉取镜像的 CAM 角色以「Agent Runtime」为载体，挂 `QcloudTCRReadOnlyAccess`（CCR 个人版也需要）；执行账号需要该角色的 `cam:PassRole`。
- 磁盘最大 20 GiB，实际可用约 19.6 GiB，所以 `diskGi` 最多 19。桌面模板加 `--desktop`，在 AGS 上工作区至少 10 GiB（E2B 为 30 GiB）。
- `sandboxURL` 留空，使用 AGS 返回的沙箱域名；网络模式为公网。
- 每个新镜像 tag 都要重新预热：标准镜像约 4 分钟，桌面镜像约 6 分钟。每次发布用新的 `--tool-name`，保留上一个沙箱工具用于回滚。

已在 AGS 上实测创建、暂停恢复、SSH、IDE、应用预览、CDP、noVNC，以及桌面 MCP 和 Blender MCP。沙箱内 Docker、多份快照和 VPC 网络尚未验收。

完整说明见仓库中的 [E2B 部署指南](https://github.com/cocofhu/grasp/blob/main/sandbox-gateway/deploy/e2b/README.md)。
