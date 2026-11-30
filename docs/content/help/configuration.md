---
title: 部署与配置 Grasp
navTitle: 部署配置
description: 选择 Docker、Kubernetes 或 E2B 后端，掌握配置入口、覆盖顺序和生效时机。
section: deploy
order: 10
keywords: [配置, YAML, env, .env, CONFIG_PATH, Compose, SBGW_CONFIG, 生产部署, Docker, Kubernetes, E2B]
---

## 选择配置入口 {#where-to-configure}

| 想改什么 | 去哪里改 | 如何生效 |
| --- | --- | --- |
| API 账号和工具平台授权 | 「设置 → 凭据」 | Agent 运行解析已绑定的凭据。更新后按提示重开受影响的会话。 |
| 模型、编码工具和推理 | 「设置 → 凭据 → 模型组」，然后在智能体里绑定 | 会话内选择从下一轮生效。自动运行采用默认组。 |
| Git 仓库、克隆授权、提交身份 | 「设置 → 仓库」 | 下次启动或恢复沙箱时解析。 |
| 沙箱容量、空闲、内存和 Agent 无动作时限 | 「设置 → 常规」 | 保存后由运行时应用，具体时机见[常规设置](/help/settings/)。 |
| 端口、数据库、用户、网关连接 | Grasp YAML 或服务进程环境变量 | 改完部署配置后重启相应服务。 |
| 镜像、模板、CPU、内存、磁盘和网络 | 对应后端的 Gateway YAML | 重启网关并用新沙箱验证。 |
| 节点目标、总时限和人工门禁 | 工作流画布 | 保存并发布，适用于后续启动的运行。 |

Grasp 通过 `CONFIG_PATH` 指定 YAML，默认路径为 `config.yaml`。Gateway 使用 `-config` 或 `SBGW_CONFIG`。部署时准备一份平台配置和一份与后端匹配的网关配置。

## 选择沙箱后端 {#backends}

| 后端 | 适用场景 | 网关配置 |
| --- | --- | --- |
| Docker | 单机演示或自托管服务 | Docker 镜像、资源限制和网络。未指定资源时共享宿主机 CPU 与内存。 |
| Kubernetes | 通过现有集群管理沙箱 | 集群访问、命名空间、调度、存储类和资源。默认每沙箱 2 CPU、4096 MiB、25 GiB。 |
| E2B | 使用模板与快照的环境 | API 地址和已构建的模板 ID，规格由实际模板决定。 |

按你的后端使用最新版部署示例。[Docker](https://github.com/cocofhu/grasp/blob/main/sandbox-gateway/deploy/docker/README.md) · [Kubernetes](https://github.com/cocofhu/grasp/blob/main/sandbox-gateway/deploy/k8s/README.md) · [E2B](https://github.com/cocofhu/grasp/blob/main/sandbox-gateway/deploy/e2b/README.md)

镜像和模板在 Gateway 配置。发布 Compose 的 `SANDBOX_IMAGE` 会映射到 Docker 网关镜像配置。Grasp 自身的 `sandbox.image` 和 `GRASP_SANDBOX_IMAGE` 已废弃。Docker 和 Kubernetes 的沙箱会保留到手动停止、关闭或取消。E2B 空闲回收默认 360 分钟，见[沙箱生命周期](/help/sandbox-lifecycle/)。

## 判断哪个值生效 {#precedence}

- 服务端普通项按**进程环境变量 → YAML → 内置默认值**取值。
- 支持在「常规」中修改的字段按**进程环境变量 → 界面保存值 → YAML → 默认值**取值。环境变量可锁定对应的界面字段。
- Compose 根目录的 `.env` 提供编排变量。服务通过 `environment` 或配置挂载获得对应值。新增键时核对实际注入位置。
- Grasp 的内存覆盖默认 `0`，沿用网关或模板。旧安装曾在界面保存覆盖时，将其改回 `0` 后新沙箱会跟随网关。

## 区分四类时限 {#time-limits}

| 参数 | 起算点与效果 |
| --- | --- |
| `sandbox.idle_ttl_minutes`，默认 360 分钟 | E2B 的模型回合结束且队列为空后，计时到期触发保存和回收。 |
| `sandbox.chat_idle_timeout_seconds`，默认 1200 秒 | 对话中持续没有输出和活动时，用于检测本轮是否卡住。 |
| 画布节点总时限，空值回退 `sandbox.agent_node_hard_cap_hours`，默认 24 小时 | 约束一个 Agent 节点的总执行时间。 |
| `sandbox.sandbox_create_timeout_seconds`，默认 1200 秒 | 等待网关报告沙箱就绪，包含冷启动准备。与网关的 finalize 时限配合。 |

## 凭据、入口和备份 {#secrets}

生产部署时设置明确的账号和 `GRASP_SECRETS_KEY`，并确认浏览器与沙箱分别能访问 `public_advertise` 和 `mcp_advertise`。专题说明：

- [存储与备份](/help/storage/)：SQLite、MySQL、PostgreSQL，凭据加密主密钥，附件目录，工作区归档与 S3，备份恢复。
- [账号与安全](/help/security/)：部署模式、登录账号与管理员、访问地址、页面嵌入、预览与分享链接。
- [本地 IDE](/help/local-ide/)：SSH 网关的配置和链路。

## 其他平台选项 {#other-options}

| 配置 | 默认 | 作用 |
| --- | --- | --- |
| `engine.node_auto_retry_max` / `GRASP_NODE_AUTO_RETRY` | `3` | 节点遇到可重试故障时的自动重试次数 |
| `sandbox.sandbox_max_attempts` / `sandbox.sandbox_retry_backoff_seconds`（`GRASP_SANDBOX_MAX_ATTEMPTS` / `GRASP_SANDBOX_RETRY_BACKOFF_SEC`） | `3` / `2` 秒 | 沙箱可重试故障的尝试次数和退避基数 |
| `sandbox.env` / `GRASP_SANDBOX_ENV` | 空 | 注入所有沙箱的通用环境变量，环境变量写法为 `K=V,K2=V2`；密钥放在凭据里，不放这里 |
| `sandbox.opencode_catalog_url` / `GRASP_OPENCODE_CATALOG_URL` | `https://models.dev/api.json` | OpenCode 模型目录，出网受限时指向镜像 |
| `github.oauth_client_id` / `GRASP_GITHUB_OAUTH_CLIENT_ID` | 空 | 勾选了 Device Flow 的 GitHub OAuth App 的 Client ID，启用「用 GitHub 登录」，见[仓库](/help/repositories/#github-login) |
| `codex_login.refresh_lead` / `check_interval` | `96h` / `10m` | Codex ChatGPT 登录在令牌到期前多久续期、多久检查一次。平台是唯一持有刷新令牌的一方，沙箱只拿到去掉刷新令牌的副本 |
| `codex_login.auth_base_url` | `https://auth.openai.com` | Codex 登录续期和设备码登录使用的认证服务，请求遵循 `HTTPS_PROXY` |
| `browser.max_tabs` 等 | `16` | 沙箱桌面预览的并发标签页上限与空闲回收，见 [Grasp 完整示例](https://github.com/cocofhu/grasp/blob/main/server/config.example.yaml) |

全部字段见[配置索引](/help/configuration-reference/)。

## 检查是否生效 {#verify}

1. 检查 Grasp `/api/health` 和 Gateway `/healthz`，然后核对启动日志中的后端和配置来源。
2. 打开「设置 → 常规」，核对实际值、来源和锁定状态。
3. 用同一个 Agent 启动测试环境，核对网关、模板、资源和预览入口。使用[首次运行指南](/guide/first-run/)检查模型和仓库。
4. 查看[配置索引](/help/configuration-reference/)以按字段查找 YAML 路径、环境变量与缺省值。完整网关字段见[部署参数参考](https://github.com/cocofhu/grasp/blob/main/CONFIGURATION.md)。
