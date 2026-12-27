---
title: 接入腾讯云 Agent Sandbox
navTitle: 腾讯云 AGS
description: 在腾讯云 Agent Sandbox（AGS）上部署并运行 Grasp 沙箱：准备镜像仓库与权限、发布沙箱工具、配置 E2B 网关并完成验证与排障。
section: deploy
order: 18.5
keywords: [腾讯云, Agent Sandbox, AGS, Agent Runtime, TCR, CCR, CAM, 沙箱工具, prepare-ags-template, tencent-ags, envd]
---

![配置并发布 AGS 沙箱工具。Gateway 调用 AGS，Runner 通过 WSS 向本池登记。验证会话、暂停和恢复。](/assets/help/video/deploy-ags-zh.mp4)


腾讯云 Agent Sandbox（AGS，隶属 Agent Runtime 产品）提供与 E2B 兼容的控制接口及私有流量通道。Grasp 可直接复用内置 E2B 网关驱动，只需在网关配置中设置 `e2b.dialect: tencent-ags`，无需额外编写适配网关。沙箱同样支持**保留内存状态的暂停与恢复**，自动空闲回收机制与标准 E2B 一致。

本章按顺序完成全流程接入：

1. 准备腾讯云资源：镜像仓库、镜像拉取角色与发布子账号权限；
2. 构建包含 `envd` 的镜像并推送至仓库；
3. 使用发布工具将镜像发布为 AGS 沙箱工具；
4. 配置沙箱网关与 Grasp 并启动；
5. 完成端到端验证。

按 [E2B 部署边界](/help/deploy-e2b/#boundary) 配置连接。Grasp 访问 Gateway 的控制地址，沙箱内的 Runner 主动连接本池 Gateway，服务商凭据保存在 Gateway。

## 与标准 E2B 的区别 {#differences}

| 维度 | 标准 E2B | 腾讯云 AGS |
| --- | --- | --- |
| 模板形态 | 通过 E2B SDK 从镜像构建模板 | 沙箱工具（Tool）直接运行容器镜像，镜像内须预装 `envd` |
| `templateID` | E2B 返回的模板 ID | 沙箱工具 ID，形如 `sdt-xxxxxxxx` |
| 准备工具 | `prepare-template.py` | `prepare-ags-template.py` |
| 网关配置 | `apiURL`（自托管另配 `sandboxURL`） | `dialect: tencent-ags`，`apiURL` 填地域地址，`sandboxURL` 留空 |
| 磁盘档位 | 由模板决定 | 仅提供 `1`、`5`、`10`、`20` GiB 四档；`20 GiB` 实际可用约 `19.6 GiB` |
| 桌面模板最低工作区 | `30 GiB` | `10 GiB` |
| 内网访问 | 自托管可在 orchestrator 设置例外 | 本文覆盖公网模式，沙箱经公网访问 Grasp 回连入口 |

在 `tencent-ags` 方言下，网关做了两项针对性适配：一是 AGS 接口上报的 `envd` 版本固定返回 `0.2.10`（与镜像内实际运行的 `envd` 无关），因此网关不再将其作为版本门槛（沙箱身份、令牌与归属校验不变），真实 `envd` 版本改由发布工具在探针阶段验证；二是启动引导进程时显式指定根目录为工作目录，避免受 AGS 默认工作目录 `/workspace` 影响。

## 准备工作 {#prerequisites}

| 项目 | 要求 |
| --- | --- |
| 地域 | 选定单个 AGS 地域（如 `ap-guangzhou`）；镜像仓库、镜像预热与沙箱工具均位于该地域 |
| 镜像仓库 | 同地域 **TCR 企业版**（推荐用于生产）或 **CCR 个人版**（适用于试用） |
| 构建机 | Linux amd64 主机，已安装 Docker 与 Python 3；建议与目标仓库同地域（完整镜像约 4 GB，跨区推送耗时可能超过 10 分钟） |
| 运行主机 | Linux amd64 和 Docker Compose。AGS 沙箱需要能访问本池启动包下载入口及 WSS 注册入口。 |
| 回连地址 | 一个**公网可达的 HTTPS 地址**，供 AGS 沙箱访问 Grasp 回连入口（`GRASP_MCP_ADVERTISE`） |

### 1. 拉取镜像的 CAM 角色 {#role}

AGS 从私有仓库拉取镜像时会扮演该角色：

1. 进入腾讯云访问管理（CAM）控制台「角色」页面，点击「新建角色」。
2. 角色载体选择「腾讯云产品服务」，服务选择 **Agent Runtime**；使用 API 或 Terraform 创建时，信任主体为 `ags.cloud.tencent.com`。
3. 关联预设策略 **`QcloudTCRReadOnlyAccess`**。使用 CCR 个人版时同样必须绑定该策略——若仅绑定 `QcloudCCRReadOnlyAccess`，创建沙箱工具会报 `AuthFailure.Registry`。
4. 填写角色名（如 `grasp-ags-pull`），记下 RoleArn：`qcs::cam::uin/<主账号 UIN>:roleName/grasp-ags-pull`。

如需最小化授权范围，可参考[腾讯云文档](https://cloud.tencent.com/document/product/1814/129691)将策略资源限定至目标镜像仓库。

### 2. 发布账号权限 {#permissions}

执行发布脚本的子账号需要以下权限（可按工具名前缀限定资源）：

| 服务 | 操作 |
| --- | --- |
| AGS | `CreatePreCacheImageTask`、`DescribePreCacheImageTask`、`CreateSandboxTool`、`DescribeSandboxToolList`；如需清理旧版本，补充 `DeleteSandboxTool` 与 `DeletePreCacheImage` |
| CAM | 对上述拉取角色的 `cam:PassRole` |
| 镜像仓库 | 镜像推送权限（可使用 CI 专用账号） |

`cam:PassRole` 自定义策略示例：

```json
{
  "version": "2.0",
  "statement": [
    {"effect": "allow", "action": ["cam:PassRole"],
     "resource": ["qcs::cam::uin/<主账号 UIN>:roleName/grasp-ags-pull"]}
  ]
}
```

### 3. 凭据 {#credentials}

接入涉及两套用途独立的凭据，均应仅通过环境变量传入，切勿写入命令历史、配置文件或代码仓库：

| 凭据 | 来源 | 使用方 |
| --- | --- | --- |
| 腾讯云 API 密钥（`TENCENTCLOUD_SECRET_ID` / `TENCENTCLOUD_SECRET_KEY`；使用 STS 临时凭证时追加 `TENCENTCLOUD_SESSION_TOKEN`） | 发布子账号的 API 密钥或临时凭证 | 发布工具：预热镜像、创建沙箱工具 |
| AGS API Key | AGS 控制台「API Key 管理」或 `CreateAPIKey` 接口 | 发布工具探针校验（`E2B_API_KEY`）及运行中的沙箱网关 |

## 第 1 步：构建并推送镜像 {#image}

AGS 直接运行容器镜像，因此镜像必须内含 `envd`。仓库附带的 `ags.Dockerfile` 会在固定摘要的 Grasp 环境镜像基础上集成[腾讯定制版 envd](https://cloud.tencent.com/document/product/1814/137275) `v0.5.14` 并写入与 E2B 模板一致的登录环境，其余内容保持不变。

在仓库根目录执行：

```bash
export SANDBOX_OCI_IMAGE=ghcr.io/cocofhu/universal-sandbox@sha256:<环境镜像 digest>
export AGS_IMAGE_TAG=<仓库地址>/<命名空间>/grasp-ags:<版本>

docker build --platform=linux/amd64 \
  -f sandbox-gateway/deploy/e2b/ags.Dockerfile \
  --build-arg BASE_IMAGE="$SANDBOX_OCI_IMAGE" \
  -t "$AGS_IMAGE_TAG" sandbox-gateway/deploy/e2b
docker push "$AGS_IMAGE_TAG"
```

记录 `docker push` 末尾输出的 `digest: sha256:…` 供下一步使用。基础环境镜像必须使用 `@sha256:` 固定；构建桌面版时替换为 `universal-sandbox:<版本>-desktop` 的摘要即可。

## 第 2 步：发布沙箱工具 {#publish}

```bash
python3 -m venv /tmp/grasp-ags-builder
/tmp/grasp-ags-builder/bin/python -m pip install -r sandbox-gateway/deploy/e2b/requirements-ags.txt

# 先在环境变量中设置 TENCENTCLOUD_SECRET_ID、TENCENTCLOUD_SECRET_KEY 和 E2B_API_KEY（AGS API Key）
/tmp/grasp-ags-builder/bin/python sandbox-gateway/deploy/e2b/prepare-ags-template.py \
  --image "$AGS_IMAGE_TAG@sha256:<push 输出的 digest>" \
  --registry-type enterprise \
  --role-arn "qcs::cam::uin/<主账号 UIN>:roleName/grasp-ags-pull" \
  --region ap-guangzhou \
  --tool-name grasp-standard-v1 \
  --name standard \
  --cpu-count 4 --memory-mb 8192 \
  --output /tmp/grasp-ags-template.json
```

| 参数 | 含义 |
| --- | --- |
| `--image` | `仓库:tag@sha256:digest`；完整引用会传给 AGS，若 tag 已被覆盖指向其他镜像，预热与创建工具均会被拒绝 |
| `--registry-type` | `enterprise`（TCR 企业版）或 `personal`（CCR 个人版） |
| `--role-arn` | 前一步创建的镜像拉取角色 ARN |
| `--tool-name` | 新建沙箱工具名称；每次发布递增版本号（如 `grasp-standard-v2`） |
| `--name` | 网关 YAML 中的模板名，对应 `sandbox.pools[]` 里的 `profile` |
| `--cpu-count` / `--memory-mb` | 沙箱计算规格；内存须为 `1024` 的整数倍 |
| `--storage-gib` | 磁盘档位，默认 `20`，可选 `1`、`5`、`10`、`20` |
| `--minimum-workspace-gib` | 创建时 `/root/workspace` 最低可用空间，默认为磁盘档位减 `1` 且须小于磁盘档位 |
| `--desktop` | 标记为桌面版镜像，额外校验桌面依赖，要求至少 `4` CPU、`8192` MiB 内存与 `10` GiB 工作区（需选用 `20` GiB 磁盘档位） |
| `--dry-run` | 仅校验参数合法性，不调用腾讯云接口 |

脚本按序执行三个阶段：

1. **预热镜像**：使用完整 `tag@digest` 引用发起预热，若 tag 指向变更会被平台直接拒绝；脚本完成后会二次校验预热摘要。
2. **创建沙箱工具**：沿用同一 `tag@digest`，配置启动命令 `/usr/bin/envd`、`/health` 健康检查、声明端口 `49983`（envd）及公网网络模式，等待进入 `ACTIVE` 后再次核验摘要。
3. **探针验证**：基于该工具启动一个禁公网出入站、5 分钟自动销毁的临时沙箱，逐项校验引导程序、`IMAGE_LEVEL`、各 Agent CLI、`envd` 版本（不低于 `0.3.0`）及实际可用空间，完成后自动清理。

参考耗时：标准镜像预热约 4 分钟，桌面镜像约 6 分钟，创建工具与探针各约十余秒；同一 tag 重复执行会自动复用已有预热缓存。

执行成功后，输出 JSON 中包含可直接写入网关配置的两段字段：

```json
{
  "status": "passed",
  "envdVersion": "0.5.14",
  "workspaceAvailableBytes": 21052461056,
  "gatewayE2B": {"dialect": "tencent-ags", "apiURL": "https://api.ap-guangzhou.tencentags.com"},
  "gatewayTemplates": {"standard": {"templateID": "sdt-xxxxxxxx", "cpuCores": 4, "memoryMB": 8192, "diskGi": 19}}
}
```

若任一阶段失败，`stage` 会标明中断阶段（`precache`、`tool`、`probe` 或 `cleanup`），`message` 给出详细原因；沙箱工具失败时 `toolStatusReason` 会附带腾讯云错误码。在 `tool` 或 `probe` 阶段失败时，脚本会保留对应沙箱工具并输出 `toolID` 便于排查，确认问题后请在 AGS 控制台手动删除。

沙箱工具在创建时刻即锁定镜像 digest——即使之后覆盖推送了同名 tag，由该工具创建的沙箱仍运行原镜像。尽管如此，生产环境仍建议每次发布使用新 tag，并在 TCR 企业版中开启 tag 不可变保护以便版本追溯。

桌面模板按相同流程单独发布：

```bash
/tmp/grasp-ags-builder/bin/python sandbox-gateway/deploy/e2b/prepare-ags-template.py \
  --image "$AGS_DESKTOP_IMAGE_TAG@sha256:<digest>" \
  --registry-type enterprise --role-arn "qcs::cam::uin/<主账号 UIN>:roleName/grasp-ags-pull" \
  --tool-name grasp-desktop-v1 --name desktop --desktop \
  --cpu-count 4 --memory-mb 8192 --minimum-workspace-gib 10 \
  --output /tmp/grasp-ags-desktop.json
```

## 第 3 步：配置网关与 Grasp {#configure}

将 `gatewayE2B` 与 `gatewayTemplates` 写入仓库外的网关 YAML（可基于 `sandbox-gateway/deploy/e2b/gateway.example.yaml` 修改）：

```yaml
driver: e2b
e2b:
  dialect: tencent-ags
  apiURL: https://api.ap-guangzhou.tencentags.com
  defaultTemplate: standard
  templates:
    standard: {templateID: sdt-xxxxxxxx, cpuCores: 4, memoryMB: 8192, diskGi: 19}
    desktop:  {templateID: sdt-yyyyyyyy, cpuCores: 4, memoryMB: 8192, diskGi: 10}
```

`sandboxURL` 保持留空，网关会自动使用 AGS 为每个沙箱分配的独立域名；仅配置单份模板时可省略 `defaultTemplate`。

在仓库外准备权限受限的环境文件（如 `/absolute/private/grasp-ags.env`）：

```dotenv
GRASP_CONFIG=/absolute/private/grasp.yaml
E2B_GATEWAY_CONFIG=/absolute/private/gateway.ags.yaml
E2B_API_KEY=<AGS API Key>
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
GRASP_SECRETS_KEY=<稳定的加密密钥>
GRASP_PUBLIC_ADVERTISE=https://grasp.example.com
GRASP_MCP_LISTEN=127.0.0.1:8094
GRASP_MCP_ADVERTISE=https://grasp-callback.example.com
```

先准备一个网关可访问的 Redis 实例。为每个资源池运行一次 `openssl rand -base64 32`，生成独立的 `SBGW_STATE_KEY` 并单独备份。如需多副本，按[网关配置](gateway.md#replicas)设置各副本的私有控制地址。更换副本时沿用这把密钥、Redis 地址和 PostgreSQL 数据库。Compose 会为网关注入 `SBGW_DB_DSN`，单独部署时需自行设置。

提前创建 S3 桶。将名为 `sandbox` 和 `gateway` 的 SSH 私钥放在 `GRASP_SSH_SECRETS_DIR`，供各控制器只读挂载。多个控制器使用同一组密钥。

- 将 `/runner` 的 WebSocket 升级转发到本池 Gateway 的 8093 端口，保留鉴权和身份请求头。每个沙箱的 Runner 仅维持一条出站连接。
- `E2B_API_KEY` 填写 AGS API Key，供沙箱网关调用 AGS 控制面。
- `SBGW_BOOTSTRAP_URL` 指向本池下载入口。跨主机时使用 HTTPS，仅将 `/bootstrap/` 转发到 Gateway 的 8091 端口。限制 Server 的 8092 端口和 Gateway 的 8090 控制端口仅供内部访问。
- 将 `GRASP_MCP_ADVERTISE` 指向 Runner 可达的独立 HTTPS 源地址。该域名仅转发至 `GRASP_MCP_LISTEN`（127.0.0.1:8094）。网页、嵌入和启动包交付使用各自的监听。
- `dialect` 与 `apiURL` 也可改由环境文件通过 `E2B_DIALECT=tencent-ags` 和 `E2B_API_URL=https://api.ap-guangzhou.tencentags.com` 传入；同时配置时以环境变量为准。

启动服务并签发安装码：

```bash
bash deploy/postgres/credentials.sh /absolute/private/postgres.env
docker compose --env-file /absolute/private/grasp-ags.env --env-file /absolute/private/postgres.env -f compose.e2b.yaml config --quiet
docker compose --env-file /absolute/private/grasp-ags.env --env-file /absolute/private/postgres.env -f compose.e2b.yaml up -d --build
docker compose --env-file /absolute/private/grasp-ags.env --env-file /absolute/private/postgres.env -f compose.e2b.yaml exec -T server /app/grasp-server setup-code
```

在网页端使用安装码创建首位管理员。如需启用桌面模板，在 `sandbox.pools[]` 中指定 `profile: desktop`。

## 第 4 步：部署验证与已知限制 {#verify}

模板探针无法替代完整业务验证。请在 Grasp 中新建 会话逐项核验：

- 会话启动成功，Agent 可正常读写 `/root/workspace` 并完成完整回合；
- 终端、浏览器 IDE（code-server）与应用预览均可用，Agent 的 MCP 调用可正常回连 Grasp；
- 手动「停止环境」后重新进入会话，确认恢复为同一沙箱且文件与后台进程完好；
- 若启用 SSH 网关，确认本地 IDE 可正常连接，见[本地 IDE](/help/local-ide/)；
- 桌面模板可正常展示远程桌面，桌面 MCP 支持截图与启动应用，Blender MCP 可正常操作场景；
- 删除会话后，确认 AGS 控制台对应沙箱实例已释放。

**已验证状态与当前限制**：在广州地域（`ap-guangzhou`）的基准验证中，沙箱创建就绪约 10–13 秒、暂停约 10 秒、恢复约 1–4 秒，SSH、IDE、预览、CDP、noVNC、桌面 MCP 与 Blender MCP 均正常工作，恢复后进程与场景保持完整。当前暂未在 AGS 上完成验证的能力包括：沙箱内 Docker-in-Docker、多份快照保留（`sandbox_backup.keep > 1`）以及 VPC 私有网络模式。

## 发布新版本与回滚 {#release}

- 升级环境镜像时，请构建新 tag（切勿覆盖已有 tag），使用新的 `--tool-name` 重新发布，将网关 YAML 中的 `templateID` 替换为新工具 ID 后重启网关。
- 保留上一版沙箱工具以便快速回滚：出现异常时将 `templateID` 切回旧值并重启网关即可，运行中的既有沙箱不受影响。
- 灰度验证时可部署独立 Gateway，用 `sandbox.default_pool` 指定新沙箱使用的资源池。
- 多地域部署时，各地域分别完成镜像预热与工具创建，并为每个地域运行独立沙箱网关（分别配置 `apiURL`、网关数据库和状态密钥）。
- 废弃的旧工具与预热缓存可在 AGS 控制台删除；仍被活动沙箱引用的预热缓存会被平台保护并拒绝删除。

费用按 AGS 的 CPU、内存运行时长与存储计费，暂停状态、镜像预热与镜像仓库单独计费，详见[腾讯云计费说明](https://cloud.tencent.com/document/product/1814/133249)。

## 排障 {#troubleshooting}

| 现象 | 原因与处理 |
| --- | --- |
| `toolStatusReason` 为 `AuthFailure.Registry` | 拉取角色缺少 `QcloudTCRReadOnlyAccess`，或角色载体未选为 Agent Runtime |
| 发布工具报错 `CreateSandboxTool was rejected` 并提示 `UnauthorizedOperation` | 发布子账号缺少 AGS 接口权限或 `cam:PassRole` 权限 |
| 报错 `does not resolve to the supplied digest` 或 `the precached image digest differs from the pinned --image digest` | 目标 tag 已被重新推送为其他镜像；重新核对摘要或换用新 tag |
| 沙箱工具状态为 `FAILED` 且原因为 `DependencyUnavailable` | 平台拉取镜像失败，常见于跨地域或第三方仓库网络波动；确认仓库与 AGS 同地域后重试 |
| 报错 `private dependency/capacity probe failed` | 镜像并非 Grasp 环境镜像，或 `envd`、CLI、引导程序与当前版本不匹配；基于匹配版本的环境镜像重新构建 |
| 提示可用空间不足 | `--minimum-workspace-gib` 超出磁盘档位实际可用空间；`20 GiB` 档位最大填 `19` |
| 会话创建后引导报错或一直超时 | 在 `tencent-ags` 模式下网关无法读取真实 `envd` 版本，依赖发布工具探针兜底；请确认沙箱工具由 `prepare-ags-template.py` 发布，手工创建的工具或旧版 `envd` 镜像会在运行阶段暴露失败 |
| 网关日志出现 `unsupported envd version` | 网关 YAML 遗漏 `dialect: tencent-ags`，或网关版本过旧 |
| 网关日志出现 `cwd '/workspace' does not exist` | 网关版本过旧，请升级至支持 `tencent-ags` 的版本 |
| 会话创建后卡在下载运行时 | 检查沙箱至本池 `SBGW_BOOTSTRAP_URL` 以及 Gateway 至 `SBGW_BOOTSTRAP_SOURCE` 的连接 |

更多字段见[网关参数](/help/gateway-reference/#e2b)，仓库完整部署说明见 [E2B 部署指南](https://github.com/cocofhu/grasp/blob/main/sandbox-gateway/deploy/e2b/README.md)。
