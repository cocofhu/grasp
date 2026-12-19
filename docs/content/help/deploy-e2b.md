---
title: 用 E2B 部署
navTitle: E2B 部署
description: 从固定摘要镜像构建 E2B 模板，将 E2B 沙箱网关与 Grasp 同机部署，配置内网例外、暂停恢复并完成验证；同样适用于腾讯云 Agent Sandbox。
section: deploy
order: 18
keywords: [E2B, Embed, AGS, 腾讯云, 模板, prepare-template, templateID, compose.e2b.yaml, 暂停, 恢复, 快照, ALLOW_SANDBOX_INTERNAL_CIDRS, 部署]
---

![动画：网关 YAML 指向 E2B 并按名称登记模板；用 @sha256 固定的镜像构建模板，临时探针 guest 核对依赖和空间，再用 compose.e2b.yaml 启动；Grasp 与网关同机 host 网络，guest 端口转成宿主 loopback；最后验收创建、暂停恢复和各个连接。](/assets/help/video/deploy-e2b-zh.mp4)

E2B 驱动支持接入 E2B Cloud、自托管 E2B / Embed 以及腾讯云 Agent Sandbox（AGS，见[接入腾讯云 Agent Sandbox](/help/deploy-ags/)）。与 Docker、Kubernetes 后端相比，E2B 沙箱支持**保留内存状态的暂停与恢复**，且自动空闲回收仅对 E2B 生效。端到端完整验证覆盖自托管 E2B / Embed；接入 E2B Cloud 时同样须按下方清单逐项验证。

## 部署边界 {#boundary}

- Linux amd64 宿主机，模板与宿主机架构保持一致。
- Grasp 与沙箱网关**必须在同一台宿主机**共享网络（`network_mode: host`）。沙箱实例（guest）的 SSH、会话、IDE、CDP、noVNC 及应用端口均由网关映射为宿主机 `127.0.0.1` 端口，不能拆分至两台主机部署。
- E2B API Key 与沙箱实例访问凭据仅保存在网关侧；浏览器仅通过 Grasp 的 `/preview/...` 访问预览。
- 沙箱实例回连 Grasp 的入口仅应转发 `/mcp/`、`/sandbox-inject/` 与 `GET /embed-api/origin/<sessionId>`，切勿暴露 `/api/` 或完整 Web 界面；用户入口与沙箱回连入口建议分开配置。
- 网关控制面仅监听 loopback，严禁将 E2B 管理端口、中继服务、CDP 或动态端口暴露至公网。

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
| `--name` | 网关 YAML 中的模板名称，对应 Grasp 命名连接里的 `profile` |
| `--minimum-workspace-gib` | 创建时 `/root/workspace` 必须满足的最低可用空间（并非磁盘硬配额） |

构建完成后，脚本会基于返回的 `templateID` 拉起一个禁用公网出入站、300 秒后自动销毁的**探针沙箱**，校验 CPU、内存、引导程序摘要、`IMAGE_LEVEL`、各编码工具 CLI 与实际可用空间，校验完毕自动销毁。成功结果中包含可直接复用的 `gatewayTemplates` 片段；如仅需校验参数计划，可附加 `--dry-run`。

如需使用桌面镜像，请以桌面版镜像摘要附加 `--desktop` 另行构建模板（至少 `4` CPU、`8192` MiB 内存、`30` GiB 空间），并在命名连接中通过 `profile: desktop` 指定。

腾讯云 Agent Sandbox（AGS）不走上述模板构建流程，而是将镜像发布为沙箱工具，详见[接入腾讯云 Agent Sandbox](/help/deploy-ags/)。

## 2. 配置并启动 {#start}

将生成的 `gatewayTemplates` 写入网关 YAML 的 `e2b.templates`：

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
| `e2b.apiURL` | 自托管控制面 API 地址 | 显式填写 `https://api.e2b.app` |
| `e2b.sandboxURL` | 自托管沙箱流量代理地址 | 通常留空 |
| `e2b.apiKey` | 自托管服务签发的 Key | E2B Cloud 签发的 Key |

仅配置一份模板时自动作为默认模板，配置多份时须指定 `defaultTemplate`。Grasp 侧不配置 `image`，并保持 `sandbox_memory_mb: 0`，实际资源由所选模板决定。

在代码仓库外创建权限受控的环境文件（例如 `/absolute/private/grasp-e2b.env`）：

```dotenv
GRASP_CONFIG=/absolute/private/grasp.yaml
E2B_GATEWAY_CONFIG=/absolute/private/gateway.e2b.yaml
E2B_API_KEY=replace-with-provider-key
SANDBOX_GATEWAY_API_KEY=replace-with-shared-gateway-key
GRASP_SECRETS_KEY=replace-with-stable-encryption-key
GRASP_PUBLIC_ADVERTISE=https://grasp.example.com
GRASP_MCP_ADVERTISE=https://grasp.example.com
```

注意区分两把密钥：`E2B_API_KEY` 用于网关调用 E2B 接口，`SANDBOX_GATEWAY_API_KEY` 用于 Grasp 与网关之间的内部鉴权，切勿混用。

```bash
docker compose --env-file /absolute/private/grasp-e2b.env -f compose.e2b.yaml config --quiet
docker compose --env-file /absolute/private/grasp-e2b.env -f compose.e2b.yaml up -d --build
```

Grasp 就绪后，使用同一环境文件签发安装码，并在网页创建首位管理员：

```bash
docker compose --env-file /absolute/private/grasp-e2b.env -f compose.e2b.yaml exec -T server /app/grasp-server setup-code
```

全新部署须使用空数据卷，网关通过自身数据库维护 E2B 资源归属。默认情况下网关监听 `127.0.0.1:8899`，Grasp 监听 `8080`。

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
- 内存快照不包含活动网络连接：终端、模型请求与 Agent 控制通道在恢复后自动重建。
- 网关数据卷保存沙箱实例的恢复凭据（目录权限 `0700`，文件权限 `0600`），应视同敏感凭据纳入备份，切勿执行 `docker compose down -v` 删除。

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
