# E2B 独立部署与配置

E2B 是 sandbox-gateway 的一种独立驱动，适用于 E2B Cloud 或自托管 E2B/Embed。使用仓库根目录的 [compose.e2b.yaml](../../../compose.e2b.yaml) 启动，并分别准备本目录的 Grasp 与 E2B gateway 配置。Docker 和 Kubernetes 使用各自的独立后端示例，配置不能混用。

请在实际使用的 E2B Cloud 或自托管 E2B/Embed 环境上执行下文的产品验收。接口回归测试无法覆盖目标网络、模板与暂停恢复。

本标准部署要求 **Linux amd64/x86-64** 宿主机与同架构的 OCI/E2B 模板。服务端镜像构建的 runtime bundle 必须与 guest 架构一致；不宣称此 Compose 在 Arm 宿主机开箱即用。定制架构部署须自行提供与 guest 匹配的运行时包并完成同等验收。

运行时 gateway 使用原生 Go 客户端，不依赖宿主机 Python SDK。Python 仅用于这里的模板构建与依赖探针。已有兼容性实测及上游限制见 [方案 issue #1111](https://github.com/cocofhu/grasp/issues/1111)；它不代替当前部署的验收。

## 部署边界

- Compose 示例使用 host 网络。Server 通过 `http://127.0.0.1:8090` 访问 Gateway。
- 将 `/runner` 的 WebSocket 升级转发到本池 Gateway 的 8093 端口，保留鉴权和身份请求头。每个沙箱的 Runner 仅维持一条出站连接。
- E2B 凭据只交给 Gateway。用户通过 Grasp 访问沙箱，控制端口仅供 Server 访问，无需映射沙箱端口。 沙箱仍按作用域接收 MCP、模型和 Git 凭据。
- `SBGW_BOOTSTRAP_URL` 指向本池下载入口。跨主机时使用 HTTPS，仅将 `/bootstrap/` 转发到 Gateway 的 8091 端口。限制 Server 的 8092 端口和 Gateway 的 8090 控制端口仅供内部访问。
- 将 `GRASP_MCP_ADVERTISE` 指向 Runner 可达的独立 HTTPS 源地址。该域名仅转发至 `GRASP_MCP_LISTEN`（127.0.0.1:8094）。网页、嵌入和启动包交付使用各自的监听。
- 用户平台来源与 guest 回连来源分开配置，例如 `https://grasp.example.com` 和 `https://callback.internal.example.com`。不配置子域名基址时预览仅走 noVNC，不需要额外域名或通配符证书；如需恢复新标签打开、取点、浮动对话与应用分享，可按连接或全局配置 `preview.expose.subdomain.base_url`（或 `GRASP_PREVIEW_EXPOSE_SUBDOMAIN_BASE_URL`），并提供通配 DNS、通配证书及保留原始 `Host` 的入口 TLS 终止（`production` 模式要求 `https` 且与平台分属不同可注册根域）。
- 只有边缘代理应能访问平台 HTTP listener。用宿主防火墙保护 Grasp 原始端口，不要把 E2B 管理端口、CDP 或动态本地端口开放到公网。

未配置子域名时，路径代理与 Docker/Kubernetes 一样在 CSP sandbox 的不透明来源中运行（不提供新标签入口），代理只服务当前沙箱代次的注册端口，并在双向剥离 E2B 路由头。启用 `subdomain` 策略后，每个活动预览获得 128-bit 随机能力子域名（会出现在 DNS 查询与 TLS SNI 中；不随分享链接撤销立即失效，随预览替换或沙箱回收失效），反代剥离所有 `Set-Cookie` 的 `Domain` 属性以隔离同基址下的不同预览，并在 E2B 沙箱暂停时自动唤醒。更换 `base_url` 后，旧基址下的预览链接返回 404、不会进入平台页面；轮换完成后仍应在边缘入口撤掉旧的通配 DNS 与证书。

## 内网访问

E2B 的沙箱出站规则与 gateway 所在网络分开。宿主机或 gateway 能访问内网 Git、模型服务、DNS 或 Grasp 回连入口，不代表 guest 也能访问。E2B 的默认规则拦截 `10.0.0.0/8`、`172.16.0.0/12`、`192.168.0.0/16` 等地址；网关创建 guest 时设置的 `allow_internet_access: true` 不会解除这项限制，`network.allowPublicTraffic: false` 则只控制沙箱公网入站。

支持 `ALLOW_SANDBOX_INTERNAL_CIDRS` 的自托管 E2B/Embed，可在 **provider 的 `orchestrator` 进程环境**中配置逗号分隔的 IP/CIDR 例外。规则顺序是 provider 内建放行、内建内网拦截，再到用户出站规则；仅设置普通 `network.allowOut` 不能覆盖内建拦截。该例外影响节点上的所有沙箱，应使用目标服务的 `/32` 地址，并保留已有例外。它只解除对应防火墙限制，不会配置 DNS 或创建路由。

部署前核对所用 E2B 版本是否支持该变量及其规则顺序，参考上游[配置定义](https://github.com/e2b-dev/runtime/blob/main/packages/orchestrator/pkg/sandbox/network/pool.go)、[默认拦截范围](https://github.com/e2b-dev/runtime/blob/main/packages/shared/pkg/sandbox-network/firewall.go)和[防火墙实现](https://github.com/e2b-dev/runtime/blob/main/packages/orchestrator/pkg/sandbox/network/firewall.go)。以下步骤用于自托管 provider；E2B Cloud 的底层网络由服务商管理，不能通过 Grasp 的 Compose 设置这个变量。

### 在哪里配置

先从 gateway 的 `e2b.apiURL` / `e2b.sandboxURL` 确认实际 provider 部署。**修改 E2B 本体的部署配置**：此变量不属于 gateway YAML、`SBGW_*`、Grasp 的 `compose.e2b.yaml` 或 guest 的环境变量。

Docker Compose 部署可在 **E2B 宿主机**用以下只读命令定位实际文件。容器名取自该机器的 `docker ps`，`e2b-orchestrator-1` 仅为示例：

```bash
e2b_orchestrator_container=e2b-orchestrator-1
docker inspect "$e2b_orchestrator_container" --format '{{index .Config.Labels "com.docker.compose.project.working_dir"}}'
docker inspect "$e2b_orchestrator_container" --format '{{index .Config.Labels "com.docker.compose.project.config_files"}}'
docker exec "$e2b_orchestrator_container" printenv ALLOW_SANDBOX_INTERNAL_CIDRS
```

例如标签显示 `/opt/e2b/compose.yaml,/opt/e2b/compose.override.yaml`，就在该部署的 `compose.override.yaml` 中合并 `orchestrator.environment`。下面两项是示例地址；实际编辑时保留已有白名单，再追加所需的 Git、模型或受控回连入口 IP。若使用内网 DNS，其服务器 IP 也需要相应放行。

```yaml
services:
  orchestrator:
    environment:
      ALLOW_SANDBOX_INTERNAL_CIDRS: "10.20.30.10/32,10.20.30.11/32"
```

Kubernetes 部署则在 **E2B provider 的 orchestrator 工作负载**中设置同名环境变量；由配置管理或 Helm 管理时修改其源配置。不要把变量加到 Grasp 或 sandbox-gateway 的 Deployment。

### 生效与验证

先安排 provider 维护窗口并按其运维流程保护正在运行的任务。更改 Compose 的环境变量后，需要重建 `orchestrator` 容器才能载入新值，单独执行 `docker compose restart` 不会载入新的容器配置。沿用原来的 Compose 文件、项目名与环境文件；上述目录和文件名的示例对应：

```bash
cd /opt/e2b
docker compose -f compose.yaml -f compose.override.yaml config --quiet
docker compose -f compose.yaml -f compose.override.yaml up -d --no-deps orchestrator
```

不要用删除卷或销毁整个部署来应用白名单。provider 重启和既有 guest 网络规则的更新行为取决于版本，不能把容器环境变量已更新当作所有沙箱立即生效。

1. 再次只读取 `ALLOW_SANDBOX_INTERNAL_CIDRS`，确认保留原有地址且新增项已进入运行中的 orchestrator。
2. 在 provider 宿主机核对目标 guest 的实际防火墙规则。使用 `slot-firewall` 的版本中，`filtered_always_allowlist` 应包含所需目标，且其放行规则位于 `filtered_always_denylist` 的拦截规则之前。核对既有 guest，也用新建 guest 验收；仅查看容器环境或空闲网络命名空间不足以证明目标 guest 已生效。
3. 分别从 provider 宿主机和 **guest 内部**检查 DNS 与应用响应，例如在替换示例域名后运行：

   ```bash
   getent ahostsv4 git.internal.example.test
   curl --connect-timeout 5 --max-time 15 -I https://git.internal.example.test/
   ```

   需要区分 DNS 与连通性时，可用 `curl --resolve git.internal.example.test:443:10.20.30.10` 配合同一 URL 保留域名及证书校验。以目标服务的 HTTP 响应或 TLS 握手为依据，不只看 `ping`、`nc` 或 TCP 端口是否打开；确认响应来自目标服务后，HTTP 401/403 应继续检查认证权限。若地址已放行仍失败，继续核对 guest 的 DNS、provider 宿主机路由及目标服务的防火墙。

## 准备环境模板

模板必须来自可审计的 Grasp **环境 OCI 镜像**，使用 `@sha256:` 固定内容。模板包含系统包、真实 Agent CLI、SSH、code-server、Chromium、原始 `grasp-bootstrap.sh` 和 `IMAGE_LEVEL`；Grasp 的 backend、页面脚本等运行时逻辑仍由服务端在创建时下发，更新逻辑无需重建环境模板。

构建命令中的 `--image` 是实际 OCI 镜像引用；`--name` 是 gateway 配置中的模板名称，会作为输出 `gatewayTemplates` 的键。`--alias` 用于 E2B 构建管理，实际 `templateID` 由 E2B 返回。这几个名字的用途不同，配置时按下文的对应关系填写。

在仓库根目录执行。API key 通过操作者环境提供，不写入配置样例、命令参数或结果文件。自托管环境按实际部署设置 `E2B_API_URL` 与 `E2B_SANDBOX_URL`；Cloud 可使用 SDK 的默认域名。

```bash
python3 -m venv /tmp/grasp-e2b-builder
/tmp/grasp-e2b-builder/bin/python -m pip install -r sandbox-gateway/deploy/e2b/requirements-build.txt

# 先设置 E2B_API_KEY，以及 SANDBOX_OCI_IMAGE=仓库/镜像@sha256:完整摘要。
# 自托管环境还需 E2B_API_URL、E2B_SANDBOX_URL；不要输出这些凭据。
/tmp/grasp-e2b-builder/bin/python sandbox-gateway/deploy/e2b/prepare-template.py \
  --image "${SANDBOX_OCI_IMAGE:?Set an immutable OCI image with sha256 digest}" \
  --alias grasp-production-v1 \
  --name standard \
  --cpu-count 2 \
  --memory-mb 3072 \
  --minimum-workspace-gib 20 \
  --output /tmp/grasp-e2b-template.json
```

使用新的版本化 alias，避免无意更新另一部署引用的 alias。工具直接使用固定 digest 镜像中已有的 bootstrap 和 `IMAGE_LEVEL`，校验其与当前 checkout 的摘要和级别一致；镜像不匹配时须选择对应镜像或重新构建环境镜像。模板准备不再上传或覆盖这两个文件，因此无需 provider 的构建文件上传接口。工具保留公开的 `PATH` 与 `PLAYWRIGHT_BROWSERS_PATH=/ms-playwright` 约定，并校验以下真实依赖：

- `claude`、`codebuddy`、`traecli`、`opencode`、`codex`、`dsh`、`kimi`，以及 Cursor 使用的 `/opt/grasp/cursor-sdk`（`@cursor/sdk`）。
- Python、Node/npm、Go、Git、curl/tar、sshd、Docker、code-server、Xvfb、x11vnc、websockify、Chromium 和 `chrome-devtools-mcp`。

不复制 E2E wire fixture，不创建替代 vendor CLI，不调用真实模型，也不将缺失 CLI 视为成功。具备可执行文件不代表已经完成 Cursor、Trae、Kimi 等厂商账号授权；实际使用仍遵守原有 workspace 凭据配置。

构建完成后，工具用返回的**实际 templateID** 创建一个禁止公网入站、禁止出网、300 秒到期销毁的临时探针 guest，确认 templateID、CPU/RAM、bootstrap 摘要、IMAGE_LEVEL、依赖与实际可用工作区空间，然后删除这个 guest。成功 JSON 包含 `templateID`、`buildID`、测得的 `workspaceAvailableBytes` 和可复制到 gateway YAML 的 `gatewayTemplates`。失败不会输出 provider 原始错误体或凭据；清理失败会保留本次探针的 `probeSandboxID` 并返回失败，须由操作者检查这一个 guest。

`diskGi: 20` 表示创建时 `/root/workspace` 所在文件系统**至少有 20 GiB 可用空间**。它不是 PVC 大小、磁盘配额，也不是每次创建都能调整的资源。CPU、RAM 和磁盘空间均须由预构建模板满足；不匹配的请求会被拒绝。需要在构建时申请空间增长时，可显式传 `--min-free-disk-mb`，工具会原样传给 SDK 的 `min_free_disk_mb`，并在结果中记录 `requestedMinFreeDiskMB`；不传则继续使用 provider 的默认策略，传 `0` 表示不请求增长。该参数要求 provider 支持且满足团队限额，部分 Embed 部署还需要开启相应功能。空间增长是尽力而为，文件系统元数据可能消耗少量空间；可为申请值预留余量，但验收仍以 `--minimum-workspace-gib` 和 guest 实测为准。例如要求 50 GiB 可用空间时，可传 `--minimum-workspace-gib 50 --min-free-disk-mb 52224`（额外申请 1 GiB）。provider 忽略申请或实际空间不足时，探针仍失败、清理临时 guest，不输出可发布模板配置。gateway 每次新建 guest 还会重新检查可用容量。

只校验计划可加 `--dry-run`：它不导入 SDK、不联系 provider、不构建模板、不创建 guest。离线单测也不依赖 SDK：

```bash
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover \
  -s sandbox-gateway/deploy/e2b -p 'test_*.py' -v
```

### 桌面模板（可选）

桌面镜像（`sandbox-gateway/sandbox/Dockerfile.desktop`，发布为 `ghcr.io/cocofhu/universal-sandbox:<版本>-desktop`）可另建一份模板，与标准模板并存。用该镜像的 `@sha256:` 摘要构建，并加 `--desktop`：

```bash
/tmp/grasp-e2b-builder/bin/python sandbox-gateway/deploy/e2b/prepare-template.py \
  --image "${SANDBOX_DESKTOP_OCI_IMAGE:?Set the desktop image with sha256 digest}" \
  --alias grasp-desktop-v1 \
  --name desktop \
  --desktop \
  --cpu-count 4 \
  --memory-mb 8192 \
  --minimum-workspace-gib 30 \
  --output /tmp/grasp-e2b-desktop-template.json
```

`--desktop` 要求至少 4 CPU、8192 MiB 内存、30 GiB 可用工作区，并在探针中额外确认 `openbox`、`plank`、`fcitx5`、`xdotool`、`wmctrl`、`import`、`blender`、`blender-mcp`，标记文件 `/etc/grasp-desktop` 与非空应用目录 `/opt/grasp-desktop/apps.json`。结果的 `gatewayTemplates.desktop` 填入 gateway YAML（见 [gateway.example.yaml](gateway.example.yaml) 中注释的 `desktop` 条目）。

选用方式：只要桌面时把它设为唯一模板或 `defaultTemplate: desktop`；两份并存时，在 Grasp 的 `sandbox.pools[]` 对应条目中设置 `profile: desktop`，该资源池新建的沙箱就会使用桌面镜像。桌面 MCP 与 Blender MCP 需在 Agent 的 MCP 页签「快捷添加」。

#### 用户验收清单（桌面模板）

本仓库不连接真实 E2B 测试，以下由部署方在自己的 E2B 上验收：

1. `prepare-template.py --desktop` 成功，结果 `desktop` 为 `true`，`gatewayTemplates.desktop` 规格与命令行一致。
2. 用 `profile: desktop` 的连接创建沙箱，沙箱控制台的「电脑」页签出现 Openbox 桌面、底部 Dock 与「我的电脑」启动台；中文输入可用（Ctrl+Space 切换拼音）。
3. 启动台打开 Mousepad，输入一行文字保存到 `/root/workspace/desktop-check.txt`；终端中能读到该文件。
4. 为 Agent 快捷添加「桌面控制」，让它截图并列出窗口；在控制台点「接管」后让它点击，返回「用户正在控制桌面」；点「交还」后再次点击成功。
5. 快捷添加「Blender」，打开 Blender 后让 Agent 通过 Blender MCP 新建一个立方体并读回场景对象列表。
6. 同一 gateway 的标准模板沙箱仍为浏览器模式（页签名为「浏览器」），浏览器 MCP 正常。

## 腾讯云 Agent Sandbox（AGS）

AGS 提供 E2B 兼容的控制 API 与私有流量，沿用本驱动，在 gateway YAML 设置 `e2b.dialect: tencent-ags`。与标准 E2B 的差异如下，gateway 和准备工具已按此处理：

- **模板是沙箱工具（Tool）。** AGS 直接运行 OCI 镜像，镜像本身必须带 envd。用 [ags.Dockerfile](ags.Dockerfile) 在固定摘要的 Grasp 环境镜像上叠加腾讯修改版 envd，再由 `prepare-ags-template.py` 预热镜像、创建 Tool 并探针验证。`templateID` 填 Tool ID（`sdt-…`）。
- **上报的 envdVersion 不可信。** AGS 的 API 固定返回 `0.2.10`，与镜像内实际 envd 无关。`tencent-ags` 下 gateway 不再以上报版本作门槛，身份、令牌和所有权校验不变；envd 能力（≥ 0.3.0、`/bin/sh`、`/usr/bin/nice`）改由准备工具在探针里实测镜像内的二进制。
- **默认工作目录。** 创建时带 `envVars`，AGS 会把 envd 的默认工作目录设为 `/workspace`。gateway 启动引导进程时显式使用 `cwd: /`，镜像不需要该目录。
- **磁盘上限。** `Resources.Storage` 只有 `1/5/10/20Gi` 四档，20Gi 实测可用约 19.6 GiB，所以 `diskGi` 最多 19。受此限制，AGS 上的桌面模板最低工作区要求是 10 GiB，而不是 E2B 的 30 GiB；Blender 工程、素材等大文件的余量会相应变小。
- **私有流量。** 沿用 provider 返回的沙箱域名，`sandboxURL` 留空。Tool 必须声明 `49983`（envd）。Runner 通过 WSS 连接本池 Gateway。

### 准备 AGS 模板

前提：

- 同地域的 TCR 企业版命名空间（生产推荐），或 CCR 个人版；
- 一个以「Agent Runtime」为载体的 CAM 角色，挂载 `QcloudTCRReadOnlyAccess`。CCR 个人版也需要这条策略，只挂 `QcloudCCRReadOnlyAccess` 时 Tool 会报 `AuthFailure.Registry`；
- 执行账号具备该角色的 `cam:PassRole`，以及 AGS 的 `CreatePreCacheImageTask`、`DescribePreCacheImageTask`、`CreateSandboxTool`、`DescribeSandboxToolList` 权限；
- 一个 AGS API Key，供探针 guest 使用。

在仓库根目录执行：

```bash
docker build --platform=linux/amd64 -f sandbox-gateway/deploy/e2b/ags.Dockerfile \
  --build-arg BASE_IMAGE="${SANDBOX_OCI_IMAGE:?Grasp environment image with sha256 digest}" \
  -t "$AGS_IMAGE_TAG" sandbox-gateway/deploy/e2b
docker push "$AGS_IMAGE_TAG"   # 记下输出的 digest

python3 -m venv /tmp/grasp-ags-builder
/tmp/grasp-ags-builder/bin/python -m pip install -r sandbox-gateway/deploy/e2b/requirements-ags.txt

# 先设置 TENCENTCLOUD_SECRET_ID、TENCENTCLOUD_SECRET_KEY 与 E2B_API_KEY（AGS API Key）；
# 使用 STS 临时凭证时另设 TENCENTCLOUD_SESSION_TOKEN。
/tmp/grasp-ags-builder/bin/python sandbox-gateway/deploy/e2b/prepare-ags-template.py \
  --image "$AGS_IMAGE_TAG@sha256:<push 输出的 digest>" \
  --registry-type enterprise \
  --role-arn "qcs::cam::uin/<主账号 UIN>:roleName/<角色名>" \
  --region ap-guangzhou \
  --tool-name grasp-standard-v1 \
  --name standard --cpu-count 4 --memory-mb 8192 \
  --output /tmp/grasp-ags-template.json
```

工具依次完成：

1. 用完整的 `tag@sha256:` 引用主动预热镜像。标签已指向别的镜像时，AGS 直接拒绝（`does not resolve to the supplied digest`）；工具再核对一次预热结果的摘要。完整镜像冷预热约 4 分钟，每个新标签都会重新预热。
2. 用同一个 `tag@sha256:` 引用创建新的 Tool：命令 `/usr/bin/envd`，`/health:49983` 健康检查，端口 `49983`，存储 `--storage-gib`（默认 20），网络 `PUBLIC`。等待 Tool 进入 `ACTIVE`，并确认 Tool 记录的镜像摘要。Tool 创建时就固定了摘要：实测之后把同一标签覆盖推送成别的镜像，新建的沙箱仍运行原镜像。仍建议每次发布使用新标签，并在 TCR 企业版开启标签不可变。
3. 用 Tool 创建一个禁止公网入站、禁止出网、300 秒后销毁的探针 guest，执行与 E2B 相同的依赖和容量检查，再加上 envd 检查，然后删除 guest。

成功结果包含 `gatewayE2B`（`dialect`、`apiURL`）和 `gatewayTemplates`，直接填入 gateway YAML：

```yaml
driver: e2b
e2b:
  dialect: tencent-ags
  apiURL: https://api.ap-guangzhou.tencentags.com
  templates:
    standard: {templateID: sdt-xxxxxxxx, cpuCores: 4, memoryMB: 8192, diskGi: 19}
```

桌面模板用桌面镜像（`universal-sandbox:<版本>-desktop` 的 digest）构建适配镜像，再加 `--desktop`。CPU 和内存要求与 E2B 相同（至少 4 CPU、8192 MiB），工作区至少 10 GiB，因此只能使用 20Gi 存储档位（`--minimum-workspace-gib` 默认是档位减 1，即 19）：

```bash
/tmp/grasp-ags-builder/bin/python sandbox-gateway/deploy/e2b/prepare-ags-template.py \
  --image "$AGS_DESKTOP_IMAGE_TAG@sha256:<push 输出的 digest>" \
  --registry-type enterprise --role-arn "qcs::cam::uin/<主账号 UIN>:roleName/<角色名>" \
  --tool-name grasp-desktop-v1 --name desktop --desktop \
  --cpu-count 4 --memory-mb 8192 --minimum-workspace-gib 10 \
  --output /tmp/grasp-ags-desktop-template.json
```

每次发布使用新的 `--tool-name`，保留上一个 Tool 用于回滚。`tool` 或 `probe` 阶段失败时（Tool 未进入 `ACTIVE`、等待超时、摘要不一致或探针失败），Tool 都会保留，结果里的 `toolID` 供排查，确认后在 AGS 控制台删除。

`tencent-ags` 下 gateway 拿不到 envd 的真实版本，只依赖准备工具的探针。手工创建的 Tool 或换了旧版 envd 的镜像，会在创建沙箱、执行引导时才失败，表现为引导报错或等到超时。遇到引导超时，先确认 Tool 是用 `prepare-ags-template.py` 发布的。每个地域使用独立的 Gateway，在 `sandbox.pools[]` 中配置资源池及对应模板的 `profile`。

桌面模板已在 AGS 上验收：Openbox 桌面、noVNC、桌面 MCP 截图与启动应用、Blender MCP 建模，暂停恢复后窗口和场景保持。尚未在 AGS 上验收的项：沙箱内 Docker、`keep > 1` 的独立快照和 VPC 网络模式。

## 两份配置文件

只使用本目录的 E2B 示例，不复制 Docker 或 Kubernetes 的配置：

- [grasp.example.yaml](grasp.example.yaml) → `/absolute/private/grasp.yaml`：平台服务、网关连接与沙箱保留策略。
- [gateway.example.yaml](gateway.example.yaml) → `/absolute/private/gateway.e2b.yaml`：E2B 控制面、私有流量代理、PostgreSQL 和模板。Gateway 安装 ID 由新库生成。

### 镜像如何变成模板

构建工具的 `--image` 是不可变 OCI 镜像输入；E2B 以它构建环境模板，并返回 `templateID`。`--alias grasp-production-v1` 是 E2B 构建管理名称；`--name standard` 是你在本 gateway 中给模板取的名字。`standard` 不会被拉取或构建成 Docker 镜像。

构建成功的结果包含：

```json
{
  "gatewayTemplates": {
    "standard": {
      "templateID": "实际构建返回的模板ID",
      "cpuCores": 2,
      "memoryMB": 3072,
      "diskGi": 20
    }
  }
}
```

将 `gatewayTemplates` 的内容填写到 gateway YAML 的 `e2b.templates`。实际 ID 与规格来自成功构建和探针验证；示例的 `2/3072/20` 不是 E2B 程序默认值。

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

只有一份模板时会自动设为默认。多份模板时设置 `defaultTemplate: standard`。可在 Grasp 的 `sandbox.pools[]` 中用 `profile: standard` 选择对应模板。

保留 `sandbox_memory_mb: 0`，Gateway 会使用所选模板的 CPU、内存和工作区规格。显式指定的资源必须与模板一致。

### 自建地址与云服务地址

| 字段 | 自建 E2B / Embed | E2B Cloud |
| --- | --- | --- |
| `e2b.apiURL` | 你的 E2B 控制 API 来源，例如 `https://api.e2b.example.com` | 显式填 `https://api.e2b.app` |
| `e2b.sandboxURL` | 你的沙箱私有流量代理来源，例如 `https://sandbox.e2b.example.com` | 通常留空，使用 provider 返回的沙箱域名 |
| `e2b.apiKey` | 自建服务颁发的 API key | 云服务 API key |

`apiURL` 必填，没有隐式云服务目标。`sandboxURL` 留空但 provider 又不返回有效域名时会报错。两项 URL 均为 HTTP(S) 来源，不带业务路径、query 或账号密码。Grasp 网页的 `public_advertise` 和沙箱回连的 `mcp_advertise` 单独设置，不是 E2B 地址。

### Compose 启动

在 checkout 外保存权限受保护的环境文件，例如 `/absolute/private/grasp-e2b.env`：

```dotenv
GRASP_CONFIG=/absolute/private/grasp.yaml
E2B_GATEWAY_CONFIG=/absolute/private/gateway.e2b.yaml
E2B_API_KEY=replace-with-provider-key
SBGW_REDIS_URL=redis://redis.example.internal:6379/0
GRASP_REDIS_URL=redis://server-redis.example.internal:6379/0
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

提前创建 S3 桶。将名为 `sandbox` 和 `gateway` 的 SSH 私钥放在 `GRASP_SSH_SECRETS_DIR`，供各控制器只读挂载。多个控制器使用同一组密钥。

在 gateway YAML 填好实际 `apiURL`、`sandboxURL` 和模板。Compose 可通过 `E2B_API_URL` / `E2B_SANDBOX_URL` / `E2B_DIALECT` 覆盖文件中的对应值；不设时保留 YAML。上述两个 key 用途不同：`E2B_API_KEY` 用于 gateway 调用 provider，`GRASP_GATEWAY_SECRET` 是 Grasp 和 gateway 共享的鉴权 key。加密密钥的生成见 [Grasp 配置示例](../../../deploy/grasp/config.example.yaml)。不要提交部署文件或密钥。

示例使用资源池 `local`。Server 从 `GRASP_GATEWAY_SECRET` 读取共享密钥，Compose 将同一密钥交给 Gateway 的 `SBGW_API_KEYS`。每个资源池使用独立生成的至少 32 字节随机密钥。

Compose 使用 `e2b-postgres` 卷保存两个 PostgreSQL 数据库。请备份两个库并单独保管 `postgres.env`。

```bash
bash deploy/postgres/credentials.sh /absolute/private/postgres.env
docker compose --env-file /absolute/private/grasp-e2b.env --env-file /absolute/private/postgres.env -f compose.e2b.yaml config --quiet
docker compose --env-file /absolute/private/grasp-e2b.env --env-file /absolute/private/postgres.env -f compose.e2b.yaml up -d --build
docker compose --env-file /absolute/private/grasp-e2b.env --env-file /absolute/private/postgres.env -f compose.e2b.yaml exec -T gateway curl -q -fsS --noproxy '*' http://127.0.0.1:8090/readyz
```

Grasp 就绪后，使用相同的 Compose 环境文件和配置文件，执行 `exec -T server /app/grasp-server setup-code`。在网页使用安装码创建首位管理员。新部署使用空卷。Gateway 从自己的数据库获取 E2B 资源归属。


直接部署二进制时，按 [Gateway 部署说明](../../GATEWAY.md) 配置连接，使用 `-config gateway.e2b.yaml` 和 `CONFIG_PATH=grasp.yaml`。可用的 provider 环境变量有 `SBGW_E2B_API_KEY`、`SBGW_E2B_API_URL`、`SBGW_E2B_SANDBOX_URL`、`SBGW_E2B_DIALECT` 、`SBGW_STATE_KEY` 和 `SBGW_REDIS_URL`。完整字段、默认值和优先级见 [配置总览](../../../CONFIGURATION.md#e2b-字段与默认值)。

首次部署应在目标 provider 上验证创建、暂停/恢复、SSH、文件、Agent/MCP 往返、IDE、预览及 CDP/noVNC。模板构建探针不替代这些运行验证。

### 同机双 Gateway

单副本保留默认值。双副本在上述 `grasp-e2b.env` 增加以下两行，并为所有 Compose 命令加上 `--profile replicas`。

```dotenv
SBGW_REPLICA_ID=a
SBGW_REPLICA_ORIGINS=a=https://gw-a.internal.example.com,b=https://gw-b.internal.example.com
```

第二个服务 `gateway-b` 固定使用 `b`。两个 HTTPS 源必须分别指向 127.0.0.1 的 8090、8190，证书由两副本信任。私有负载均衡器（例如 `127.0.0.1:8290`）将 Server 控制请求转到这两个端口，修改 `grasp.yaml` 中同一池的 `control_url: http://127.0.0.1:8290`。控制和转发必须保留鉴权头、Grasp 请求头及 HTTP/1.1 Upgrade，禁用自动重试。沙箱入口只将 `/bootstrap/` 转给 8091、8191，将 `/runner` 的 WSS 升级转给 8093、8193。两副本共用原有的 8092 包源、PostgreSQL、Redis 和状态密钥。必需的 `GRASP_REDIS_URL` 用于 Server 设备登录、会话通知和临时增量，与 Gateway 的 `SBGW_REDIS_URL` 分开配置。

```bash
pool=(docker compose --env-file /absolute/private/grasp-e2b.env --env-file /absolute/private/postgres.env -f compose.e2b.yaml --profile replicas)
"${pool[@]}" config --quiet
"${pool[@]}" up -d --build
"${pool[@]}" exec -T gateway curl -q -fsS --noproxy '*' http://127.0.0.1:8090/readyz
"${pool[@]}" exec -T gateway-b curl -q -fsS --noproxy '*' http://127.0.0.1:8190/readyz
```

在全新模板中保留 `/grasp-bootstrap.sh` 和 `/etc/grasp-image-level`，不预装 Runner 或密钥。启动脚本停止已有的系统 SSH 服务后重新创建 `/run/sshd`。不要将 22 端口映射给用户。Gateway 经 `sandboxURL` 私有代理访问 envd 的 49983 端口，校验容量和 Runner 身份。业务 SSH 由 Runner 开流。

## 状态与生命周期

[双 Gateway 故障演练](recovery.md)提供本地替身和独立 Embed 临时机的命令，覆盖原生暂停丢回执后的自动确认、手动唤醒及 Connect 结果丢失。

E2B 恢复记录和访问凭证保存在 Gateway 的 PostgreSQL 数据库中。创建独立的 32 字节密钥（例如运行 `openssl rand -base64 32`）并通过 `SBGW_STATE_KEY` 注入。用 `SBGW_REDIS_URL` 配置 Redis。请分别备份数据库和该密钥。缺少密钥会导致已有沙箱无法重新连接。

gateway 恢复 guest、连接凭据和 Runtime 绑定，Grasp 保留原沙箱记录。内存快照不等于网络连接快照，终端、模型请求和 Agent 控制连接仍需重建，不承诺正在进行的网络请求无缝继续。

Grasp 的空闲回收与手动「停止环境」使用同一条保存流程，E2B 不另做文件备份。`sandbox.idle_ttl_minutes`（默认 360，从模型回合结束开始计时）只对 E2B 生效，Docker/K8s 不因空闲回收；`sandbox.max_sandboxes`（默认 15）和 `sandbox_backup.keep`（默认 1）继续作用于所有用途/后端。唯一的 E2B 专用项是 `sandbox.memory_trim_*`：模型回合结束 10 分钟后，Grasp 在 guest 内清理页面缓存并整理内存碎片，让 balloon 的空闲页上报把整块内存还给主机大页池；它不停止 guest，也不影响进程内存。详见 [生命周期说明](../../../docs/content/help/sandbox-lifecycle.md)。

### 标准 E2B 接口

- `keep: 1`：调用官方 `POST /sandboxes/{id}/pause`，请求 `memory: true`、`requireHealthyGuest: true`；恢复调用原 ID 的 `connect`。不创建额外独立快照。
- `keep > 1`：空闲保存用官方 `POST /sandboxes/{id}/snapshots` 创建具名内存快照，保存成功后删除源 guest 以释放计算资源；这份快照就是本次保存的确切状态，不再紧接着生成另一份暂停快照。保留最近 N 个独立快照，超出部分用 `DELETE /templates/{id}` 删除。磁盘上的实际对象数不等于 N。从独立快照恢复后若切回原生暂停，仍被该 guest 引用的基础模板保留为依赖，取消 guest 后继续清理，不作为可选择的历史恢复点。多份保留会增加保存时间和存储占用；provider 必须支持官方独立快照 API 及相应 envd 版本。
- 原生暂停恢复使用原 guest；独立快照保存完成后从该确切快照新建 provider guest。原 guest 必须明确不存在，且最新快照可用，才能执行后者；Gateway 保持原有沙箱 ID，新实例使用自己的连接凭据向 Grasp 注册。不从更旧的快照或空白模板悄悄恢复。保存成功到恢复之间的外部网络连接仍需重建。
- 快照名称、不可变模板 ID、创建/恢复/删除意图保存在 gateway 私有 journal。请求超时后先查询并认领结果，不能无条件再创建。无法确认的操作保留重试记录；尤其快照已发送但尚无可查询别名时，取消不会伪报全部清理完成。
- 取消运行删除所属 guest 和 gateway 创建的独立快照，接口失败继续重试。完成表示标准 API 已接受删除且 guest 查询不存在，**不表示宿主机磁盘立刻腾空**；共享层与物理 GC 由 provider 负责。Grasp 不再要求 `snapshotKeep` 或 `snapshot-status` 私有扩展，也不读取物理回收字节数。

官方暂停的可恢复性和持久化时机由 provider 合同负责；Grasp 不额外承诺对象存储上传或底层进程退出凭证。上传故障、断电保护与物理 GC 应在部署层监控。自建增强版可以在标准接口内部维护这些保障，但不能成为通用客户端的必要条件。

### 全新安装的恢复边界

从空库开始，使用本次构建的 Server、Gateway 和 Runner 包。PostgreSQL 保存池身份、加密的 E2B 恢复记录和每次写入的版本。各副本使用同一池密钥、提供方账号、控制面及私有代理地址。没有旧版文件日志、目录锁或就地迁移步骤。

原生暂停收到 204 后若 Gateway 退出，Server 的定时清理或显式唤醒会重新取得工作区写权，按原分配确认保存。状态查询不会替代释放确认。若 Connect 成功但凭据未落库，显式唤醒会在原实例上重新取得私有凭据。独立快照则按源实例、模板 ID、恢复操作号和新 Runner 绑定核对迟到结果。未确认时保留记录。

新建 guest 仍默认 `autoPause=true`，provider 租约是 gateway 不可用时的兜底，不是 Grasp 的空闲计时。运行任务期间 gateway 持续续租，自建部署须另行配置足够的最长运行时长或滚动租约策略。provider 自行暂停的历史 guest 直接走原生恢复，不重复调用暂停制造新恢复点。恢复保留原有端口，现存 TCP 连接会断开后重建。

pause/resume 仍需在目标 provider 版本上单独验收。gateway 对恢复阶段的 provider 5xx 和临时控制面传输失败，会在同一个 provider guest 上做有界重试；启动恢复与显式 start 共用这条路径。仍必须在目标部署检查应用、SSH、IDE、CDP 和 Docker，而不能只看 “provider running”。失败应保留安全状态证据并处理本部署拥有的 guest，不自动降级成新建空白 guest。

不支持 `preserveData` 的 reinstall；需要保留数据的重装必须先有明确的快照/迁移流程。普通无保留 reinstall 会销毁后重建。此模式也不接受宿主路径挂载，应使用原有 bundle 注入机制；不要把此限制包装成与 PVC 相同的持久化保证。
