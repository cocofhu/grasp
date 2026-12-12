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
| 模型、编码工具与推理参数 | 「设置 → 凭据 → 模型组」，再绑定至智能体 | 会话中切换从下一轮生效；工作流自动执行采用默认组。 |
| Git 仓库、克隆授权与提交身份 | 「设置 → 仓库」 | 沙箱下次启动或恢复时解析。 |
| 沙箱容量、空闲回收、内存与 Agent 无活动超时 | 「设置 → 常规」 | 保存后由运行时应用，各字段时机见[常规设置](/help/settings/)。 |
| 端口、数据库、用户与网关连接 | Grasp YAML 或服务端环境变量 | 修改后重启对应服务。 |
| 镜像、模板、CPU、内存、磁盘与网络 | 对应后端的沙箱网关 YAML | 重启网关后新建沙箱验证。 |
| 节点指令、总时限与人工门禁 | 工作流画布 | 保存并发布，对后续启动的运行生效。 |

Grasp 通过 `CONFIG_PATH` 指定配置文件，默认读取 `config.yaml`；沙箱网关通过 `-config` 或 `SBGW_CONFIG` 指定配置。每次部署需准备一份 Grasp 服务端配置和一份与目标后端匹配的网关配置。

## 选择沙箱后端 {#backends}

| 后端 | 适用场景 | 网关配置重点 |
| --- | --- | --- |
| Docker | 本机演示或单机自托管 | 容器镜像、资源上限与网络；未设资源限制时共享宿主机 CPU 与内存。 |
| Kubernetes | 复用现有集群调度沙箱 | 集群访问凭证、命名空间、调度策略、存储类与资源配额；默认每沙箱 `2` CPU、`4096` MiB 内存、`25` GiB 磁盘。 |
| E2B | 基于微虚拟机模板与快照运行 | API 地址与已构建的模板 ID，实际资源规格由模板决定。 |

按目标后端查阅对应部署教程：[Docker](/help/deploy-docker/) · [Kubernetes](/help/deploy-kubernetes/) · [E2B](/help/deploy-e2b/) · [公有云沙箱](/help/deploy-cloud/)。

镜像与模板统一由沙箱网关管理。发布版 Compose 中的 `SANDBOX_IMAGE` 会映射到 Docker 网关镜像配置；Grasp 服务端原有的 `sandbox.image` 与 `GRASP_SANDBOX_IMAGE` 已废弃。Docker 与 Kubernetes 沙箱会持续运行至手动停止、关闭会话或取消运行；E2B 默认空闲回收时间为 `360` 分钟，详见[沙箱生命周期](/help/sandbox-lifecycle/)。

## 判断哪个值生效 {#precedence}

- 服务端常规配置按 **进程环境变量 → YAML → 内置默认值** 解析。
- 支持在「设置 → 常规」中编辑的字段按 **进程环境变量 → 界面保存值 → YAML → 内置默认值** 解析；设置了对应环境变量时会锁定界面字段。
- Compose 根目录的 `.env` 仅向编排模板传参，服务进程通过 `environment` 或挂载的配置文件读取实际值；新增变量时请核对容器侧的注入映射。
- Grasp 的内存覆盖默认为 `0`（跟随网关或模板规格）。若历史安装曾在界面保存过非零覆盖值，改回 `0` 后新建沙箱即恢复跟随网关配置。

## 区分四类时限 {#time-limits}

| 参数 | 起算时机与作用 |
| --- | --- |
| `sandbox.idle_ttl_minutes`（默认 `360` 分钟） | E2B 沙箱在完整模型回合结束且队列为空后开始计时，到期后自动保存快照并回收。 |
| `sandbox.chat_idle_timeout_seconds`（默认 `1200` 秒） | 对话回合执行期间持续无输出与无活动时，用于判定回合是否卡住。 |
| 画布节点总时限（留空回退 `sandbox.agent_node_hard_cap_hours`，默认 `24` 小时） | 限制单个 Agent 节点的累计执行时长。 |
| `sandbox.sandbox_create_timeout_seconds`（默认 `1200` 秒） | 等待沙箱网关报告沙箱就绪（含冷启动初始化），需与网关的初始化超时（`server.finalizeTimeoutSeconds`）配合设置。 |

## 凭据、入口与备份 {#secrets}

生产部署须配置显式管理员账号与 `GRASP_SECRETS_KEY`，并确认浏览器与沙箱分别可访问 `public_advertise` 和 `mcp_advertise`。专题说明见：

- [存储与备份](/help/storage/)：SQLite、MySQL、PostgreSQL 数据库选型，凭据加密主密钥，附件目录，工作区归档与 S3，以及备份恢复流程。
- [账号与安全](/help/security/)：部署模式、登录账号与管理员权限、对外与回连地址、页面嵌入以及预览与分享链接的安全边界。
- [本地 IDE](/help/local-ide/)：内置 SSH 网关配置与连接方式。

## 其他平台选项 {#other-options}

| 配置 | 默认值 | 作用 |
| --- | --- | --- |
| `engine.node_auto_retry_max` / `GRASP_NODE_AUTO_RETRY` | `3` | 节点遇到可重试故障时的自动重试次数 |
| `engine.session_runs` / `GRASP_SESSION_RUNS` | `false` | 为只含 input、agent、output 节点和 success、rollback 连线的新运行启用会话执行 |
| `sandbox.sandbox_max_attempts` / `sandbox.sandbox_retry_backoff_seconds`（`GRASP_SANDBOX_MAX_ATTEMPTS` / `GRASP_SANDBOX_RETRY_BACKOFF_SEC`） | `3` / `2` 秒 | 沙箱可重试故障的重试次数与退避基数 |
| `sandbox.env` / `GRASP_SANDBOX_ENV` | 空 | 注入所有沙箱的通用环境变量（环境变量格式为 `K=V,K2=V2`）；敏感密钥请放入凭据页，切勿配置于此 |
| `sandbox.opencode_catalog_url` / `GRASP_OPENCODE_CATALOG_URL` | `https://models.dev/api.json` | OpenCode 模型目录地址，出网受限时可指向内网镜像 |
| `github.oauth_client_id` / `GRASP_GITHUB_OAUTH_CLIENT_ID` | 空 | 已启用 Device Flow 的 GitHub OAuth App Client ID，用于开启「用 GitHub 登录」，见[仓库与 Git 授权](/help/repositories/#github-login) |
| `codex_login.refresh_lead` / `codex_login.check_interval` | `96h` / `10m` | Codex ChatGPT 登录令牌提前续期时间与检查周期；刷新令牌仅由平台持有，沙箱只获取剥离刷新令牌后的副本 |
| `codex_login.auth_base_url` | `https://auth.openai.com` | Codex 登录续期与设备码登录的认证服务地址，请求遵循 `HTTPS_PROXY` |
| `browser.max_tabs` 等 | `16` | 沙箱桌面预览的并发标签页上限与空闲回收参数，见 [Grasp 完整示例配置](https://github.com/cocofhu/grasp/blob/main/server/config.example.yaml) |

完整服务端字段列表见[配置项索引](/help/configuration-reference/)。

## 检查配置是否生效 {#verify}

1. 分别访问 Grasp `/api/health` 与沙箱网关 `/healthz`，并核对启动日志中打印的后端类型与配置来源。
2. 打开「设置 → 常规」，确认各项参数的生效值、配置来源与环境变量锁定状态。
3. 使用目标 Agent 新建一个 Solo 会话，核对所连网关、模板、资源规格与预览入口；可结合[首次运行](/guide/first-run/)逐项核验模型与仓库克隆。
4. 如需查阅网关与沙箱内部完整参数，见[网关参数](/help/gateway-reference/)及仓库中的[部署参数参考](https://github.com/cocofhu/grasp/blob/main/CONFIGURATION.md)。
