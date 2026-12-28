---
title: 连接沙箱 Gateway
navTitle: Gateway 与预览
description: 配置 Gateway 资源池、后端驱动与预览暴露策略，并排查沙箱启动与网络连通性问题。
section: deploy
order: 30
keywords: [Gateway, 网关, preview, 预览, Runner, Runtime, subdomain, E2B, healthcheck]
---

## 连接 Gateway {#connect}

使用同一提交构建 Server、Gateway 和 Runtime 包。为 `sandbox.pools` 中的每个池填写唯一的 `id`、HTTP(S) 控制地址 `control_url` 和独立密钥的环境变量名 `api_key_env`。HTTPS 默认使用系统根证书校验主机名，可通过 `ca_file` 为该池指定独立的 PEM 信任根。多池时必须设置 `sandbox.default_pool`，供未指定池的新分配使用。已有项目保留原绑定。

在 Gateway 设置私有 `SBGW_CONTROL_ADDR`、`SBGW_POOL_ID`、至少 32 字节的独立密钥 `SBGW_API_KEYS`、`SBGW_RUNNER_ADDR` 和 `SBGW_RUNNER_URL=wss://pool.example.com/runner`。

全新安装时，Gateway 在 PostgreSQL 中登记池 ID、签名密钥和驱动资源目标的校验值。重启时，即使池内没有沙箱也会核对。Kubernetes 会核对 API 地址、命名空间名称及其实际 UID。E2B 和 AGS 会核对 API 地址、协议、凭据指纹和沙箱流量目标。包含 Server 列表的旧摘要无法复用。

Server 扩缩容不影响沙箱地址或连接数。保持本池注册入口稳定。

## 多副本网关 {#replicas}

同池副本应连接同一 Kubernetes 集群和命名空间，或同一 E2B 服务。Docker 每个数据库仅运行一个 Gateway，设置 `SBGW_CONTROL_ADDR=127.0.0.1:8090` 并留空 `SBGW_STATE_KEY`。

所有 Gateway 均需设置 `SBGW_REDIS_URL`。本地 Docker Compose 已提供仅通过 Unix 套接字访问的 Redis。每次 Runner 登记产生唯一的连接代次，同一次启动内重连保留启动绑定。连接租期为 30 秒，持有副本每 10 秒续期一次。新登记可直接接管，无需等待旧租约到期。旧连接不能续期或释放新归属。Redis 失联会导致就绪检查和新开流失败。

设置 `SBGW_CONTROL_ADDR=:8090` 和 `control_url: http://gateway:8090`。Kubernetes 和 E2B 多副本部署为每个 Gateway 分配唯一的 `SBGW_REPLICA_ID`（如 `a` 或 `b`），全部副本配置同一份 `SBGW_REPLICA_ORIGINS=a=https://gw-a.internal,b=https://gw-b.internal`。每个私有 HTTPS 地址只指向指定副本的控制端口，使用系统信任的证书，保留 HTTP/1.1 升级并关闭重试。单副本留空这两个设置。

任一已配置副本均可报告在线状态和接入开流请求。入口最多转发一次，持有者复核池、实例、启动绑定和连接代次。旧代次在下发前被拒绝并要求重新定位。回执丢失时结果未知，网关不会自动重发。

Gateway 排空或暂时失联时，Runner 只向原资源池的地址重新登记，可能连到池内另一副本。重试窗口从 250 毫秒开始逐次翻倍，上限为 15 秒。每次等待时长在窗口的一半到整个窗口之间随机选取。连接持续超过一分钟后，窗口重置。

新副本接管后，原副本可转发新的开流请求，原有会话流无法再提交新命令。只要沙箱和 Worker 仍在运行，已开始的任务就会继续。用原任务操作号接回即可，重新登记不会重放任务。

同池副本使用同一个独立的 PostgreSQL 数据库、Redis 地址和状态密钥。配置 `SBGW_DB_DSN`、`SBGW_REDIS_URL` 和 `SBGW_STATE_KEY`。用 `openssl rand -base64 32` 为每个池生成一次密钥，单独备份。Kubernetes 和 E2B 单副本也需要这三个设置。

## 云端驱动 {#cloud}

每个资源池配置一种驱动，参见 [Docker](/help/deploy-docker/)、[Kubernetes](/help/deploy-kubernetes/) 或 [E2B](/help/deploy-e2b/)。Gateway 负责平台凭据、镜像、模板和资源配额。

## 应用预览 {#preview}

使用 `set_preview` 登记本地应用端口。Server 通过当前项目的 Runtime 访问应用。需要独立预览页面时，为独立域名配置 `preview.expose.subdomain.base_url`、通配 DNS 和 HTTPS。Server 校验预览登记并提供元素选择脚本。

## 网络方向 {#network}

每个沙箱的 Runner 只向本池 Gateway 建立一条出站 WSS。将 `/runner` 的升级请求、鉴权与身份头转发到 8093。启动包使用 `SBGW_BOOTSTRAP_URL` 和短授权。MCP、产物和授权引用继续使用各自的授权入口。

## 排查启动异常 {#diagnose}

在每个 Gateway 的内部控制端口检查探针。排空时 `/readyz` 和新业务请求返回 503，`/healthz` 仍返回 200，直到在途请求完成或达到 10 秒期限。再查看 Server 的 `/api/health`。如果资源已创建但项目没有就绪，检查沙箱内到本池 Gateway 的路由、证书信任和运行包下载。恢复时请成套使用原资源池密钥和数据库。

任一资源池可用时 Server 即可启动。离线池里的项目仍保留原绑定，实时状态暂时未知。新建沙箱失败时，请先检查默认池。Server 不会自动改用其他池。
