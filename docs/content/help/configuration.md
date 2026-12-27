---
title: 部署与配置 Grasp
navTitle: 部署配置
description: 选择 Docker、Kubernetes 或 E2B 后端，掌握配置入口、覆盖顺序与生效时机。
section: deploy
order: 10
keywords: [配置, YAML, env, .env, CONFIG_PATH, Compose, SBGW_CONFIG, 生产部署, Docker, Kubernetes, E2B]
---

## 选择配置入口 {#where-to-configure}

| 配置内容 | 配置入口 | 生效时机 |
| --- | --- | --- |
| API 账号与工具平台授权 | 「设置 → 凭据」 | Agent 运行时按绑定解析凭据；更新后按提示重开受影响的会话。 |
| 模型、编码工具与推理参数 | 「设置 → 凭据 → 模型组」，再绑定至智能体 | 会话中切换从下一轮生效。 |
| Git 仓库、克隆授权与提交身份 | 「设置 → 仓库」 | 沙箱下次启动或恢复时解析。 |
| 沙箱容量、空闲回收、内存与 Agent 无活动超时 | 「设置 → 常规」 | 保存后由运行时应用，各字段时机见[常规设置](/help/settings/)。 |
| 端口、数据库、用户与 Gateway 资源池 | Grasp YAML 或服务端环境变量 | 修改后重启对应服务。 |
| 镜像、模板、CPU、内存、磁盘与网络 | 对应后端的 Gateway YAML | 重启 Gateway 后新建沙箱验证。 |

Grasp 通过 `CONFIG_PATH` 指定配置文件，默认读取 `config.yaml`；Gateway 通过 `-config` 或 `SBGW_CONFIG` 指定配置。在 Server 端登记各个资源池，再为每个 Gateway 设置对应的驱动配置。

在 Server 配置 `sandbox.pools[].control_url`。在 Gateway 设置匹配的 `SBGW_POOL_ID`、私有控制地址 `SBGW_CONTROL_ADDR`、独立监听地址 `SBGW_RUNNER_ADDR` 和本池唯一的 `SBGW_RUNNER_URL`。发布版 Compose 根据 `SBGW_RUNNER_PORT` 配置 Gateway 的登记端口和 WSS 地址。沙箱通过短授权从 Gateway 的 8091 端口下载启动包。Gateway 经 Server 的私有 8092 端口读取已发布的批次。MCP、产物和授权引用使用独立鉴权的平台入口。

## 选择沙箱后端 {#backends}

| 后端 | 适用场景 | Gateway 配置重点 |
| --- | --- | --- |
| Docker | 本机演示或单机自托管 | 容器镜像、资源上限与网络；未设资源限制时共享宿主机 CPU 与内存。 |
| Kubernetes | 复用现有集群调度沙箱 | 集群访问凭证、命名空间、调度策略、存储类与资源配额；默认每沙箱 `2` CPU、`4096` MiB 内存、`25` GiB 磁盘。 |
| E2B | 基于微虚拟机模板与快照运行 | API 地址与已构建的模板 ID，实际资源规格由模板决定。 |

按目标后端查阅对应部署教程：[Docker](/help/deploy-docker/) · [Kubernetes](/help/deploy-kubernetes/) · [E2B](/help/deploy-e2b/) · [公有云沙箱](/help/deploy-cloud/)。

Gateway 管理沙箱镜像与模板。发布版 Compose 将 `SANDBOX_IMAGE` 传给 Docker Gateway。关闭单个会话后，项目沙箱仍会保留。E2B 默认空闲回收时间为 `360` 分钟，详见[沙箱生命周期](/help/sandbox-lifecycle/)。

## 判断哪个值生效 {#precedence}

- 服务端常规配置按 **进程环境变量 → YAML → 内置默认值** 解析。
- 支持在「设置 → 常规」中编辑的字段按 **进程环境变量 → 界面保存值 → YAML → 内置默认值** 解析；设置了对应环境变量时会锁定界面字段。
- Compose 根目录的 `.env` 仅向编排模板传参，服务进程通过 `environment` 或挂载的配置文件读取实际值；新增变量时请核对容器侧的注入映射。
- Grasp 的内存覆盖默认为 `0`（跟随 Gateway 或模板规格）。若历史安装曾在界面保存过非零覆盖值，改回 `0` 后新建沙箱即恢复跟随 Gateway 配置。

## 区分四类时限 {#time-limits}

| 参数 | 起算时机与作用 |
| --- | --- |
| `sandbox.idle_ttl_minutes`（默认 `360` 分钟） | E2B 沙箱在完整模型回合结束且队列为空后开始计时，到期后自动保存快照并回收。 |
| `sandbox.chat_idle_timeout_seconds`（默认 `1200` 秒） | 对话回合执行期间持续无输出与无活动时，用于判定回合是否卡住。 |
| `sandbox.sandbox_create_timeout_seconds`（默认 `1200` 秒） | 等待 Gateway 报告沙箱就绪（含冷启动初始化），需与 Gateway 的初始化超时（`server.finalizeTimeoutSeconds`）配合设置。 |

## 凭据、入口与备份 {#secrets}

生产部署须配置显式管理员账号与 `GRASP_SECRETS_KEY`，并确认浏览器与沙箱分别可访问 `public_advertise` 和 `mcp_advertise`。专题说明见：

- [存储与备份](/help/storage/)：PostgreSQL、MySQL 数据库选型，凭据加密主密钥，附件目录，工作区归档与 S3，以及备份恢复流程。
- [账号与安全](/help/security/)：部署模式、登录账号与管理员权限、对外与回连地址、页面嵌入以及预览与分享链接的安全边界。
- [本地 IDE](/help/local-ide/)：内置 SSH 网关配置与连接方式。

## 其他平台选项 {#other-options}

| 配置 | 默认值 | 作用 |
| --- | --- | --- |
| `sandbox.env` / `GRASP_SANDBOX_ENV` | 空 | 注入所有沙箱的通用环境变量（环境变量格式为 `K=V,K2=V2`）；敏感密钥请放入凭据页，切勿配置于此 |
| `sandbox.opencode_catalog_url` / `GRASP_OPENCODE_CATALOG_URL` | `https://models.dev/api.json` | OpenCode 模型目录地址，出网受限时可指向内网镜像 |
| `github.oauth_client_id` / `GRASP_GITHUB_OAUTH_CLIENT_ID` | 空 | 已启用 Device Flow 的 GitHub OAuth App Client ID，用于开启「用 GitHub 登录」，见[仓库与 Git 授权](/help/repositories/#github-login) |
| `codex_login.refresh_lead` / `codex_login.check_interval` | `96h` / `10m` | Codex ChatGPT 登录令牌提前续期时间与检查周期；刷新令牌仅由平台持有，沙箱只获取剥离刷新令牌后的副本 |
| `codex_login.auth_base_url` | `https://auth.openai.com` | Codex 登录续期与设备码登录的认证服务地址，请求遵循 `HTTPS_PROXY` |
| `plugins.desktop-browser.max_tabs` 等 | `16` | 沙箱桌面预览的并发标签页上限与空闲回收参数，见 [Grasp 完整示例配置](https://github.com/cocofhu/grasp/blob/main/deploy/grasp/config.example.yaml) |

完整服务端字段列表见[配置项索引](/help/configuration-reference/)。

## 检查配置是否生效 {#verify}

1. 访问 Grasp 的 `/api/health`。在每个 Compose Gateway 容器内执行 `curl -q -fsS --noproxy '*' http://127.0.0.1:8090/readyz`。成功表示 Gateway 本机控制端口的 `/readyz` 检查通过。再从启动日志核对资源池和驱动。
2. 打开「设置 → 常规」，确认各项参数的生效值、配置来源与环境变量锁定状态。
3. 使用目标 Agent 新建会话，核对所连资源池、模板、资源规格与预览入口；可结合[首次运行](/guide/first-run/)逐项核验模型与仓库克隆。
4. 如需查阅 Gateway 与沙箱内部完整参数，见[Gateway 参数](/help/gateway-reference/)及仓库中的[部署参数参考](https://github.com/cocofhu/grasp/blob/main/CONFIGURATION.md)。
