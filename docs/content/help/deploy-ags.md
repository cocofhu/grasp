---
title: 接入腾讯云 Agent Sandbox
navTitle: 腾讯云 AGS
description: 把 Grasp 的沙箱跑在腾讯云 Agent Sandbox（AGS）上：准备镜像仓库和权限，发布沙箱工具，配置 E2B 网关，验收与排障。
section: deploy
order: 18.5
keywords: [腾讯云, Agent Sandbox, AGS, Agent Runtime, TCR, CCR, CAM, 沙箱工具, prepare-ags-template, tencent-ags, envd]
---

![动画：网关 YAML 沿用 E2B 驱动并设置 dialect: tencent-ags、地域 apiURL 和沙箱工具 ID；构建机用 ags.Dockerfile 加入 envd 并推送，prepare-ags-template.py 预热镜像、创建沙箱工具并探针验证；Grasp 与网关同机，网关用 AGS API Key 调用控制 API，经 8081 中继连到沙箱；最后验收创建、暂停恢复和各个连接。](/assets/help/video/deploy-ags-zh.mp4)

腾讯云 Agent Sandbox（AGS，属于 Agent Runtime 产品）提供与 E2B 兼容的控制接口和私有流量通道。Grasp 用现有的 E2B 网关驱动接入它，只需在网关配置里设置 `e2b.dialect: tencent-ags`，不用另写适配网关。沙箱同样支持**连内存一起暂停和恢复**，空闲回收规则与 E2B 一致。

本章按顺序走完一次接入：

1. 准备腾讯云资源：镜像仓库、拉取角色和账号权限；
2. 构建带 envd 的镜像并推送；
3. 用发布工具把镜像发布成 AGS 沙箱工具；
4. 配置网关和 Grasp 并启动；
5. 验收。

部署边界（Grasp 与网关同机、凭据只留在网关等）与 [E2B 部署](/help/deploy-e2b/#boundary)相同，这里不再重复。

## 与标准 E2B 的区别 {#differences}

| 方面 | 标准 E2B | 腾讯云 AGS |
| --- | --- | --- |
| 模板 | E2B 用 SDK 从镜像构建模板 | 沙箱工具（Tool），直接运行镜像，镜像里必须带 envd |
| `templateID` | E2B 返回的模板 ID | 沙箱工具 ID，形如 `sdt-xxxxxxxx` |
| 准备工具 | `prepare-template.py` | `prepare-ags-template.py` |
| 网关配置 | `apiURL`，自托管再加 `sandboxURL` | `dialect: tencent-ags`，`apiURL` 填地域地址，`sandboxURL` 留空 |
| 磁盘 | 由模板决定 | 只有 1、5、10、20 GiB 四档；20 GiB 实际可用约 19.6 GiB |
| 桌面模板的最低工作区 | 30 GiB | 10 GiB |
| 内网访问 | 自托管可在 orchestrator 设置例外 | 本章只覆盖公网模式，沙箱经公网访问 Grasp 回连入口 |

网关在 `tencent-ags` 下的两处适配：AGS 接口上报的 envd 版本固定为 `0.2.10`，与镜像里实际运行的 envd 无关，所以不再以它为门槛（沙箱身份、令牌和归属校验不变）；启动引导进程时显式使用根目录作为工作目录，不受 AGS 默认工作目录 `/workspace` 影响。envd 的实际版本改由发布工具在探针里检查。

## 准备工作 {#prerequisites}

| 项目 | 要求 |
| --- | --- |
| 地域 | 选定一个 AGS 地域，例如 `ap-guangzhou`。镜像仓库、预热和沙箱工具都在这个地域 |
| 镜像仓库 | 同地域的 **TCR 企业版**（推荐用于生产）或 **CCR 个人版**（适合试用） |
| 构建机 | Linux amd64，装有 Docker 和 Python 3；最好在腾讯云同地域，完整镜像约 4 GB，跨境推送可能要 10 分钟以上 |
| 运行主机 | 与 [E2B 部署](/help/deploy-e2b/#boundary)相同：Linux amd64，Docker Compose，Grasp 与网关同机 |
| 回连地址 | 一个**从公网可达的 HTTPS 地址**，供沙箱访问 Grasp 的回连入口（`GRASP_MCP_ADVERTISE`） |

### 1. 拉取镜像的 CAM 角色 {#role}

AGS 拉取私有仓库的镜像时会扮演这个角色。

1. 打开腾讯云访问管理控制台，进入「角色」，单击「新建角色」。
2. 角色载体选「腾讯云产品服务」，再选 **Agent Runtime**。用 API 或 Terraform 创建时，信任主体为服务 `ags.cloud.tencent.com`。
3. 授予预设策略 **`QcloudTCRReadOnlyAccess`**。用 CCR 个人版时也要这条：只挂 `QcloudCCRReadOnlyAccess` 时，沙箱工具会因 `AuthFailure.Registry` 创建失败。
4. 填写角色名，例如 `grasp-ags-pull`，记下 RoleArn：`qcs::cam::uin/<主账号 UIN>:roleName/grasp-ags-pull`。

需要精细授权时，可以按[腾讯云文档](https://cloud.tencent.com/document/product/1814/129691)的最小权限示例，把资源限定到你的仓库。

### 2. 发布账号的权限 {#permissions}

运行发布工具的子账号需要以下权限，可以只授权给发布用的工具名前缀：

| 服务 | 操作 |
| --- | --- |
| AGS | `CreatePreCacheImageTask`、`DescribePreCacheImageTask`、`CreateSandboxTool`、`DescribeSandboxToolList`，回收旧版本时再加 `DeleteSandboxTool`、`DeletePreCacheImage` |
| CAM | 对上一步角色的 `cam:PassRole` |
| 镜像仓库 | 推送权限（CI 账号即可） |

`cam:PassRole` 的自定义策略示例：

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

接入用到两套凭据，用途不同，都只从环境变量提供，不写进命令、配置文件或仓库：

| 凭据 | 从哪里来 | 谁使用 |
| --- | --- | --- |
| 腾讯云 API 密钥（`TENCENTCLOUD_SECRET_ID` / `TENCENTCLOUD_SECRET_KEY`；用 STS 临时凭证时另加 `TENCENTCLOUD_SESSION_TOKEN`） | 发布账号的 API 密钥或临时凭证 | 发布工具：预热镜像、创建沙箱工具 |
| AGS API Key | AGS 控制台的 API Key 管理，或 `CreateAPIKey` 接口 | 发布工具的探针（`E2B_API_KEY`），以及运行中的网关 |

## 第 1 步：构建并推送镜像 {#image}

AGS 直接运行镜像，所以镜像里要有 envd。仓库提供的 `ags.Dockerfile` 在固定 digest 的 Grasp 环境镜像上加入[腾讯修改版 envd](https://cloud.tencent.com/document/product/1814/137275) `v0.5.14`，并写入与 E2B 模板相同的登录环境，其他内容保持原样。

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

记下 `docker push` 最后一行输出的 `digest: sha256:…`，下一步要用。环境镜像必须用 `@sha256:` 固定；桌面镜像换成 `universal-sandbox:<版本>-desktop` 的 digest 即可。

## 第 2 步：发布沙箱工具 {#publish}

```bash
python3 -m venv /tmp/grasp-ags-builder
/tmp/grasp-ags-builder/bin/python -m pip install -r sandbox-gateway/deploy/e2b/requirements-ags.txt

# 先在环境中设置 TENCENTCLOUD_SECRET_ID、TENCENTCLOUD_SECRET_KEY 和 E2B_API_KEY（AGS API Key）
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
| `--image` | `仓库:tag@sha256:digest`。完整引用会传给 AGS：tag 已指向别的镜像时，预热和创建工具都会被拒绝 |
| `--registry-type` | `enterprise`（TCR 企业版）或 `personal`（CCR 个人版） |
| `--role-arn` | 第 1 步准备的拉取角色 |
| `--tool-name` | 新的沙箱工具名，每次发布换一个版本号，例如 `grasp-standard-v2` |
| `--name` | 网关里的模板名，也是 Grasp 命名连接里的 `profile` |
| `--cpu-count` / `--memory-mb` | 沙箱规格；内存必须是 1024 的整数倍 |
| `--storage-gib` | 磁盘档位，默认 20，可选 1、5、10、20 |
| `--minimum-workspace-gib` | 创建时 `/root/workspace` 至少要有的可用空间，默认是磁盘档位减 1，必须小于磁盘档位 |
| `--desktop` | 镜像是桌面版；同时检查桌面依赖，要求至少 4 CPU、8192 MiB、10 GiB 工作区，因此只能用 20 GiB 档位 |
| `--dry-run` | 只校验参数，不连接腾讯云 |

工具按顺序执行：

1. **预热镜像**。用完整的 `tag@digest` 引用，tag 被改指向别的镜像时平台直接拒绝；工具再核对一次预热结果的 digest。
2. **创建沙箱工具**：同样用 `tag@digest` 引用；启动命令 `/usr/bin/envd`，`/health` 健康检查，声明端口 49983（envd）和 8081（网关中继），公网网络。等它进入 `ACTIVE`，并再次核对 digest。
3. **探针**：用这个工具起一个禁止公网入站和出网、5 分钟后销毁的临时沙箱，检查引导程序、`IMAGE_LEVEL`、各 Agent CLI、envd 版本（不低于 0.3.0）和实际可用空间，然后删除它。

实测耗时：标准镜像预热约 4 分钟，桌面镜像约 6 分钟，工具创建和探针各十几秒。同一个 tag 重复运行时会复用已有预热。

成功时输出的 JSON 里有两段可以直接用的配置：

```json
{
  "status": "passed",
  "envdVersion": "0.5.14",
  "workspaceAvailableBytes": 21052461056,
  "gatewayE2B": {"dialect": "tencent-ags", "apiURL": "https://api.ap-guangzhou.tencentags.com"},
  "gatewayTemplates": {"standard": {"templateID": "sdt-xxxxxxxx", "cpuCores": 4, "memoryMB": 8192, "diskGi": 19}}
}
```

失败时 `stage` 字段说明卡在哪一步（`precache`、`tool`、`probe` 或 `cleanup`），`message` 给出原因，沙箱工具失败时 `toolStatusReason` 是腾讯云的错误码。`tool` 和 `probe` 阶段失败时（工具未进入 `ACTIVE`、等待超时、digest 不一致或探针失败），沙箱工具都会保留，`toolID` 供排查，确认后在 AGS 控制台删除。

沙箱工具在创建时就固定了镜像 digest。实测把同一个 tag 覆盖推送成别的镜像后，用这个工具新建的沙箱仍运行原来的镜像。即便如此，仍建议每次发布用新 tag，并在 TCR 企业版开启 tag 不可变，避免排查时对不上版本。

桌面模板单独发布一份：

```bash
/tmp/grasp-ags-builder/bin/python sandbox-gateway/deploy/e2b/prepare-ags-template.py \
  --image "$AGS_DESKTOP_IMAGE_TAG@sha256:<digest>" \
  --registry-type enterprise --role-arn "qcs::cam::uin/<主账号 UIN>:roleName/grasp-ags-pull" \
  --tool-name grasp-desktop-v1 --name desktop --desktop \
  --cpu-count 4 --memory-mb 8192 --minimum-workspace-gib 10 \
  --output /tmp/grasp-ags-desktop.json
```

## 第 3 步：配置网关和 Grasp {#configure}

把 `gatewayE2B` 和 `gatewayTemplates` 填进网关 YAML（以 `sandbox-gateway/deploy/e2b/gateway.example.yaml` 为基础，保存在仓库外）：

```yaml
driver: e2b
e2b:
  dialect: tencent-ags
  apiURL: https://api.ap-guangzhou.tencentags.com
  stateDir: /data/e2b
  defaultTemplate: standard
  templates:
    standard: {templateID: sdt-xxxxxxxx, cpuCores: 4, memoryMB: 8192, diskGi: 19}
    desktop:  {templateID: sdt-yyyyyyyy, cpuCores: 4, memoryMB: 8192, diskGi: 10}
```

`sandboxURL` 不填，网关使用 AGS 为每个沙箱返回的域名。只有一份模板时可以省略 `defaultTemplate`。

环境文件放在仓库外并限制权限，例如 `/absolute/private/grasp-ags.env`：

```dotenv
GRASP_CONFIG=/absolute/private/grasp.yaml
E2B_GATEWAY_CONFIG=/absolute/private/gateway.ags.yaml
E2B_API_KEY=<AGS API Key>
SANDBOX_GATEWAY_API_KEY=<Grasp 与网关共享的 key>
GRASP_SECRETS_KEY=<稳定的加密密钥>
GRASP_PUBLIC_ADVERTISE=https://grasp.example.com
GRASP_MCP_ADVERTISE=https://grasp-callback.example.com
```

- `E2B_API_KEY` 填 AGS API Key，网关用它调用 AGS。
- `GRASP_MCP_ADVERTISE` 必须是 AGS 沙箱能从公网访问的 HTTPS 地址，只需转发 `/mcp/`、`/sandbox-inject/` 和 `GET /embed-api/origin/<runID>`，见 [E2B 部署边界](/help/deploy-e2b/#boundary)。
- 也可以不在 YAML 里写 `dialect` 和 `apiURL`，改在环境文件中设置 `E2B_DIALECT=tencent-ags` 和 `E2B_API_URL=https://api.ap-guangzhou.tencentags.com`；两边都设置时以环境变量为准。

启动并签发安装码：

```bash
docker compose --env-file /absolute/private/grasp-ags.env -f compose.e2b.yaml config --quiet
docker compose --env-file /absolute/private/grasp-ags.env -f compose.e2b.yaml up -d --build
docker compose --env-file /absolute/private/grasp-ags.env -f compose.e2b.yaml exec -T server /app/grasp-server setup-code
```

在网页用安装码创建首位管理员。要使用桌面模板时，在 Grasp 的命名连接里写 `profile: desktop`。

## 第 4 步：验收 {#verify}

模板探针不代替运行验证。通过 Grasp 新建 Solo 会话，逐项确认：

- 会话创建成功，Agent 能读写 `/root/workspace` 并完成一轮回复；
- 终端、浏览器 IDE（code-server）、应用预览可用，Agent 的 MCP 调用能回到 Grasp；
- 手动「停止环境」后再次进入，恢复的是同一个沙箱，文件和后台进程都还在；
- 开启 SSH 网关时，本地 IDE 能连接，见[本地 IDE](/help/local-ide/)；
- 桌面模板能看到桌面画面，桌面 MCP 能截图、启动应用，Blender MCP 能操作场景；
- 删除会话后，AGS 控制台里对应的沙箱实例已释放。

本仓库已在广州地域用网关代码实测：创建并就绪约 10–13 秒，暂停约 10 秒，恢复约 1–4 秒，SSH、IDE、预览、CDP、noVNC、桌面 MCP 和 Blender MCP 均正常，恢复后进程和场景保持。尚未在 AGS 上验收：沙箱内 Docker、多份快照（`solo_backup.keep > 1`）和 VPC 网络模式。

## 发布新版本与回滚 {#release}

- 每次升级环境镜像：构建新 tag（不要覆盖已有 tag），用新的 `--tool-name` 发布，把网关 YAML 的 `templateID` 换成新工具 ID 后重启网关。
- 保留上一个沙箱工具。出现问题时把 `templateID` 改回旧值即可回滚；已经存在的沙箱不受影响。
- 灰度：在同一网关里登记新旧两个模板名，或单独起一个网关，通过 Grasp 命名连接的 `profile` 或 `default_gateway` 放量。
- 多地域：每个地域各自预热、各自建工具，每个地域运行一个网关（`apiURL`、`stateDir` 各不相同）。
- 不再使用的旧工具和预热缓存可以在 AGS 控制台删除；仍被沙箱引用的预热缓存会被平台拒绝删除。

计费按 AGS 的 CPU、内存运行时长和存储计算，暂停状态、预热和镜像仓库另计，见[腾讯云计费说明](https://cloud.tencent.com/document/product/1814/133249)。

## 排障 {#troubleshooting}

| 现象 | 原因与处理 |
| --- | --- |
| `toolStatusReason` 为 `AuthFailure.Registry` | 拉取角色缺少 `QcloudTCRReadOnlyAccess`，或角色载体不是 Agent Runtime |
| 发布工具提示 `CreateSandboxTool was rejected` 且带 `UnauthorizedOperation` | 发布账号缺少 AGS 操作权限或 `cam:PassRole` |
| `does not resolve to the supplied digest`，或 `the precached image digest differs from the pinned --image digest` | tag 已被推送成别的镜像。重新确认 digest，或换一个新 tag |
| 沙箱工具 `FAILED`，原因为 `DependencyUnavailable` | 平台拉取镜像失败，多见于第三方仓库或网络抖动。确认仓库在同地域后重试 |
| `private dependency/capacity probe failed` | 镜像不是 Grasp 环境镜像，或 envd、CLI、引导程序与当前代码版本不匹配。用与 Grasp 版本对应的环境镜像重建 |
| 可用空间不足 | `--minimum-workspace-gib` 超过磁盘档位的实际可用空间；20 GiB 档位最多填 19 |
| 会话创建后引导报错或一直等到超时 | 网关在 `tencent-ags` 下拿不到 envd 的真实版本，只依赖发布工具的探针。确认沙箱工具是用 `prepare-ags-template.py` 发布的：手工创建的工具，或换成旧版 envd 的镜像，会在这一步才失败 |
| 网关日志 `unsupported envd version` | 网关配置漏了 `dialect: tencent-ags`，或网关版本太旧 |
| 网关日志 `cwd '/workspace' does not exist` | 网关版本太旧，升级到支持 `tencent-ags` 的版本 |
| 会话创建后卡在下载运行时 | 沙箱访问不到 `GRASP_MCP_ADVERTISE`。确认它是公网可达的 HTTPS 地址，且只开放回连所需路径 |

更多配置项见[网关配置索引](/help/gateway-reference/#e2b)，仓库中的完整说明见 [E2B 部署指南](https://github.com/cocofhu/grasp/blob/main/sandbox-gateway/deploy/e2b/README.md)。
