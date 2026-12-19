---
title: 连接沙箱网关
navTitle: 网关与预览
description: 配置沙箱网关连接、后端驱动与预览暴露策略，并排查沙箱启动与网络连通性问题。
section: deploy
order: 30
keywords: [Gateway, 网关, preview, 预览, direct, subdomain, private_endpoints, E2B, healthz]
---

## 连接 Grasp 与沙箱网关 {#connect}

![动画：direct 模式下 Grasp 直连沙箱端点；gateway 模式下所有数据经网关的 v2 认证通道。](/assets/help/video/transport-zh.mp4)

1. 按 [Docker](/help/deploy-docker/)、[Kubernetes](/help/deploy-kubernetes/) 或 [E2B](/help/deploy-e2b/) 部署教程部署并配置沙箱网关；容器镜像、模板与资源配额均由网关侧统一管理。
2. 在 Grasp 的 `sandbox.gateways` 列表中为每个网关填写唯一的 `id` 和 `url`。用 `api_key_env` 指定保存网关密钥的环境变量。请求网关的 `/healthz` 确认服务就绪。
3. 为每个连接选择 `transport`。列表项默认使用 `gateway`，通过需要密钥的网关通道转发数据。Grasp 可直连沙箱端点时可选 `direct`。省略整个列表时，Grasp 使用本机 `local` 连接，以 `direct` 模式访问 `http://127.0.0.1:8899`。
4. 只有一个连接时 Grasp 自动选用。多个连接时须将 `sandbox.default_gateway` 设为新沙箱使用的连接 ID。已有沙箱继续使用创建时的连接。

完整连接参数、资源配额与后端字段见[部署参数参考](https://github.com/cocofhu/grasp/blob/main/CONFIGURATION.md)与[网关契约](https://github.com/cocofhu/grasp/blob/main/GATEWAY.md)。

## 接入公有云沙箱 {#cloud}

Grasp 以命名网关的方式接入执行环境：每个网关实例运行一种驱动，单个 Grasp 服务可同时登记多个网关。E2B Cloud 及兼容 E2B 协议的服务（如[腾讯云 Agent Sandbox](/help/deploy-ags/)）可直接使用 [E2B 驱动](/help/deploy-e2b/)；其他云厂商的沙箱 API 可通过实现最小网关契约的适配网关接入，详见[接入公有云沙箱](/help/deploy-cloud/)。

## 配置应用预览 {#preview}

此项配置决定沙箱内的应用预览如何暴露给浏览器；Agent 登记预览、点选标注与分享链接的使用方式见[应用预览与标注](/help/preview/)。

| 策略 | 效果 |
| --- | --- |
| `auto`（默认） | 公网可达的直连环境采用直连模式；私有端点或经网关鉴权传输的环境在配置了子域名基址时采用子域名模式，未配置则隐藏该预览入口。 |
| `subdomain` | 基于 `preview.expose.subdomain.base_url` 与泛域名解析为每个预览分配独立子域名。 |
| `none` | 关闭该预览暴露方式。 |
| `direct` | 仅在采用直连传输的命名网关连接中单独配置。 |

在 `production` 模式下启用子域名预览时，必须使用 HTTPS 且配置与平台不同的根域，防止预览页跨站读取平台 Cookie；预览链接本身应视作访问凭证妥善保管。CDP 与 noVNC 始终经由平台代理访问，原始端口仅保留在内网服务侧，不直接对外暴露。如需从桌面 IDE 连接沙箱，见[本地 IDE](/help/local-ide/)。

## 核对网络可达性 {#network}

排查连通性时需分别验证「Grasp → 沙箱」与「沙箱 → Grasp」两个方向：Docker 环境重点核查容器 DNS、宿主机端口转发与防火墙规则；Kubernetes 环境重点核查 Pod DNS、NetworkPolicy 与出口访问控制；E2B 环境采用独立的内网访问策略，按 [E2B 部署](/help/deploy-e2b/#internal-network)配置允许访问的目标网段。

## 排查创建与恢复异常 {#diagnose}

先查看会话的沙箱信息面板中的状态提示，再对照沙箱网关日志定位原因。模板缺失、资源规格不匹配、仓库授权失败以及等待容量配额均可能导致沙箱无法就绪；修改配置后建议新建一个 Solo 会话验证。空闲回收与恢复机制见[沙箱生命周期](/help/sandbox-lifecycle/)，常见故障排查步骤见[常见问题](/help/troubleshooting/)。
