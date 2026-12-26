---
title: 连接沙箱 Runner
navTitle: Runner 与预览
description: 配置 Runner 资源池、后端驱动与预览暴露策略，并排查沙箱启动与网络连通性问题。
section: deploy
order: 30
keywords: [Gateway, 网关, preview, 预览, Runner, Runtime, subdomain, E2B, healthcheck]
---

## 连接 Runner {#connect}

使用同一提交构建 Server、Gateway 和 Runtime 包。为 `sandbox.runners` 中的每个池填写唯一的 `id`、HTTP(S) 控制地址 `control_url` 和独立密钥的环境变量名 `api_key_env`。HTTPS 默认使用系统根证书校验主机名，可通过 `ca_file` 为该池指定独立的 PEM 信任根。多池时必须设置 `sandbox.default_runner`，供未指定池的新分配使用。已有项目保留原绑定。

Runner 设置内部 HTTP 监听地址 `SBGW_CONTROL_ADDR`、`GRASP_RUNNER_ID`、`SBGW_API_KEYS` 和 `GRASP_RUNNER_SERVERS`。每个池使用一个至少 32 字节的随机密钥，在 Server 与 Runner 分别注入相同值。Server 的 HTTPS 地址必须允许沙箱访问。

全新安装时，Gateway 在 PostgreSQL 中登记池 ID、签名密钥和驱动资源目标的校验值。重启时，即使池内没有沙箱也会核对。Kubernetes 会核对 API 地址、命名空间名称及其实际 UID。E2B 和 AGS 会核对 API 地址、协议、凭据指纹和沙箱流量目标。包含 Server 列表的旧摘要无法复用。

`GRASP_RUNNER_SERVERS` 用英文逗号分隔各 Server 副本的 HTTPS 地址。扩缩容、调整顺序或替换地址都不会改变池身份。Gateway 重启时保留已有沙箱的恢复记录。新建、冷重建或重装的沙箱使用新地址。运行中的沙箱仍使用原地址，请在它们切换前保持原入口可达。

## 多副本网关 {#replicas}

同池副本应连接同一 Kubernetes 集群和命名空间，或同一 E2B 服务。Docker 每个数据库仅运行一个 Gateway，设置 `SBGW_CONTROL_ADDR=127.0.0.1:8090` 并留空 Redis 配置。

把同池 Gateway 副本放在内部 Service 后，在每个副本设置 `SBGW_CONTROL_ADDR=:8090`，在 Server 的对应池设置 `control_url: http://gateway:8090`。只允许 Server 访问该端口，跨信任边界使用 HTTPS。

同池副本使用同一个独立的 PostgreSQL 数据库、Redis 地址和状态密钥。配置 `SBGW_DB_DSN`、`SBGW_REDIS_URL` 和 `SBGW_STATE_KEY`。用 `openssl rand -base64 32` 为每个池生成一次密钥，单独备份。Kubernetes 和 E2B 单副本也需要这三个设置。

## 云端驱动 {#cloud}

每个资源池配置一种驱动，参见 [Docker](/help/deploy-docker/)、[Kubernetes](/help/deploy-kubernetes/) 或 [E2B](/help/deploy-e2b/)。Runner 负责平台凭据、镜像、模板和资源配额。

## 应用预览 {#preview}

使用 `set_preview` 登记本地应用端口。Server 通过当前项目的 Runtime 访问应用。需要独立预览页面时，为独立域名配置 `preview.expose.subdomain.base_url`、通配 DNS 和 HTTPS。Server 校验预览登记并提供元素选择脚本。

## 网络方向 {#network}

Server 通过 HTTP(S) 调用各池的内部 Gateway。请保留 `/_grasp/runtime` 的 WebSocket 升级、鉴权和身份请求头，供沙箱 Runtime 回连。沙箱还需能访问 `server.mcp_advertise` 以下载运行包并调用工具。

## 排查启动异常 {#diagnose}

在每个 Runner 的内部控制端口检查探针。排空时 `/readyz` 和新业务请求返回 503，`/healthz` 仍返回 200，直到在途请求完成或达到 10 秒期限。再查看 Server 的 `/api/health`。如果资源已创建但项目没有就绪，检查沙箱内到 Server 的路由、证书信任和运行包下载。恢复时请成套使用原资源池密钥和数据库。

任一资源池可用时 Server 即可启动。离线池里的项目仍保留原绑定，实时状态暂时未知。新建沙箱失败时，请先检查默认池。Server 不会自动改用其他池。
