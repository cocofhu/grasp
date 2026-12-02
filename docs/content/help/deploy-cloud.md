---
title: 接入公有云沙箱
navTitle: 公有云沙箱
description: 通过 E2B 兼容服务或自定义适配网关接入云厂商沙箱，了解最小网关契约、运行时引导、v2 数据通道与多网关登记。
section: deploy
order: 19
keywords: [腾讯云, AGS, 公有云, 云沙箱, 适配网关, 网关契约, E2B, 命名连接, gateways, default_gateway, v2, grasp doctor]
---

![动画：适配网关对 Grasp 暴露健康、创建、查询、列表、日志、删除和可选的 v2 连接接口；grasp doctor --run-demo 经运行时注入创建沙箱并清理；网关把请求翻译成厂商 API；最后逐项验收。](/assets/help/video/deploy-cloud-zh.mp4)

Grasp 不直接对接各云厂商私有 API，而是统一通过**沙箱网关**创建和连接沙箱。每个网关实例运行单一驱动，一个 Grasp 服务可同时登记多个命名网关。按所用云服务选择接入路径：

| 目标服务 | 接入方式 |
| --- | --- |
| E2B Cloud 或 E2B 兼容服务 | 直接使用仓库内置的 E2B 驱动，见 [E2B 部署](/help/deploy-e2b/) |
| 腾讯云 Agent Sandbox（AGS） | 复用 E2B 驱动并配置 `e2b.dialect: tencent-ags`，将镜像发布为沙箱工具，见[接入腾讯云 Agent Sandbox](/help/deploy-ags/) |
| 其他云厂商的沙箱 API | 实现一个遵循下方最小契约的适配网关，将请求转换为目标厂商 API |

## 最小网关契约 {#contract}

| 能力 | 接口要求 |
| --- | --- |
| 健康检查 | `GET /healthz` 返回 `2xx` |
| 创建 | `POST /api/v1/sandboxes`，接受镜像、环境变量、标签、端口、资源与 `config.bundleUrl`；返回 `202` 与状态 `creating`（拉取镜像阶段可返回 `pulling`） |
| 查询 | `GET /api/v1/sandboxes/{id}` 返回当前状态与服务端点 |
| 列表 | `GET /api/v1/sandboxes?label=key:value`，多个标签按交集（AND）过滤 |
| 删除 | `DELETE /api/v1/sandboxes/{id}` 返回 `2xx` |
| 日志 | `GET /api/v1/sandboxes/{id}/logs?tail=` 返回 `{content}`；不支持时返回 `501` |
| 就绪 | 状态进入 `running` 并返回 `session` 端点 |
| 鉴权 | Bearer Token：网关侧配置 `SBGW_API_KEYS`，Grasp 侧配置 `GRASP_SANDBOX_GATEWAY_API_KEY` |

完整接口定义见仓库中的[网关契约](https://github.com/cocofhu/grasp/blob/main/GATEWAY.md#minimum-compatible-api)。

## 沙箱运行时要求 {#runtime}

- 沙箱镜像仅封装基础环境与入口脚本 `/grasp-bootstrap.sh`。Grasp 在创建请求的环境变量中注入 `GRASP_RUNTIME_URL` 与下载凭证，引导程序拉取运行时包并启动；无法拉取时容器以退出码 `1` 退出。
- 运行中的沙箱通过 SSH 热更新运行时包。退出码 `4` 表示新运行时包依赖更新版本的基础镜像，因此升级顺序始终为**先升级 Grasp 服务端，再切换新沙箱镜像**。
- 沙箱内部必须能连通 `server.mcp_advertise`，用于拉取运行时包、配置包、产物文件与回连 MCP；网关数据通道不替代该路径。

## 数据通道 {#data-plane}

SSH、会话与 IDE 端口均具备独立鉴权，可在网络互通时直连。当 Grasp 位于云厂商专有网络外部时，适配网关可实现可选的 **v2 认证通道**：

- `GET /api/v2/info` 声明协议版本、端口、profile 与支持的能力；
- `GET /api/v2/sandboxes/{nativeID}/connect/{guestPort}` 升级为 `grasp-tcp-v1` 协议，统一转发沙箱内各项服务流量；
- 链路中间的反向代理须透传 WebSocket Upgrade 并支持长连接；
- CDP 与 noVNC 始终保持私有，浏览器侧沿用 Grasp 会话鉴权。

详细协议见[数据通道说明](https://github.com/cocofhu/grasp/blob/main/sandbox-gateway/gateway/docs/API.md#authenticated-tcp-transport-v2)。

## 在 Grasp 登记多个网关 {#named-connections}

```yaml
sandbox:
  gateway_url: https://gateway-docker.example.test
  gateway_transport: gateway
  gateways:
    - id: docker-v1
      url: https://gateway-docker.example.test
      api_key_env: DOCKER_GATEWAY_KEY
    - id: cloud-v1
      url: https://gateway-cloud.example.test
      api_key_env: CLOUD_GATEWAY_KEY
      profile: standard
  default_gateway: cloud-v1
```

- 新建沙箱默认路由至 `default_gateway`（或 `GRASP_SANDBOX_DEFAULT_GATEWAY`）；已有沙箱继续沿用创建时的网关连接，工作区不会自动跨网关迁移。
- 连接 `id` 会编码进沙箱 ID 作为永久路由键；只要仍有沙箱在使用该连接，切勿重命名或更改其目标地址。
- 命名连接默认采用 `gateway` 传输模式；API Key 仅驻留服务端，不会暴露至浏览器地址或沙箱环境。
- 修改网关列表或默认网关后需重启 Grasp。

## 验证 {#verify}

```bash
grasp doctor --run-demo
```

该命令会依次校验网关健康状态、经标准运行时注入路径创建沙箱、检查产物隔离性并自动清理资源。完成后再通过真实会话验证终端、Agent 往返调用、浏览器 IDE、应用预览与删除后清理；私有网络部署另需确认 v2 通道稳定连通。
