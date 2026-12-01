---
title: 接入公有云沙箱
navTitle: 公有云沙箱
description: 用 E2B 兼容服务或自写的适配网关接入云厂商沙箱，了解最小网关契约、运行时引导、数据通道和多网关登记。
section: deploy
order: 19
keywords: [腾讯云, AGS, 公有云, 云沙箱, 适配网关, 网关契约, E2B, 命名连接, gateways, default_gateway, v2, grasp doctor]
---

![动画：适配网关对 Grasp 暴露健康、创建、查询、列表、日志、删除和可选的 v2 连接接口；grasp doctor --run-demo 经运行时注入创建沙箱并清理；网关把请求翻译成厂商 API；最后逐项验收。](/assets/help/video/deploy-cloud-zh.mp4)

Grasp 不直接调用云厂商的 API，而是通过**网关**创建和连接沙箱。每个网关部署运行一种驱动，一个 Grasp 可以登记多个网关。按你的服务选择接入方式：

| 你的服务 | 做法 |
| --- | --- |
| E2B Cloud 或 E2B 兼容服务 | 直接用仓库里的 E2B 驱动，见 [E2B 部署](/help/deploy-e2b/) |
| 腾讯云 Agent Sandbox（AGS） | 用 E2B 驱动并设置 `e2b.dialect: tencent-ags`，镜像发布为沙箱工具，见 [E2B 部署中的 AGS 一节](/help/deploy-e2b/#ags) |
| 其他云厂商的沙箱 API | 写一个适配网关，实现下面的最小契约，把请求翻译成厂商 API |

## 最小网关契约 {#contract}

| 能力 | 接口 |
| --- | --- |
| 健康检查 | `GET /healthz` 返回 2xx |
| 创建 | `POST /api/v1/sandboxes`，接受镜像、环境变量、标签、端口、资源和 `config.bundleUrl`；返回 `202`，状态 `creating`，下载镜像时可以是 `pulling` |
| 查询 | `GET /api/v1/sandboxes/{id}` 返回状态和端点 |
| 列表 | `GET /api/v1/sandboxes?label=key:value`，多个标签取交集 |
| 删除 | `DELETE /api/v1/sandboxes/{id}` 返回 2xx |
| 日志 | `GET /api/v1/sandboxes/{id}/logs?tail=` 返回 `{content}`；不支持时返回 `501` |
| 就绪 | 状态 `running`，并带 `session` 端点 |
| 鉴权 | Bearer token，网关侧 `SBGW_API_KEYS`，Grasp 侧 `GRASP_SANDBOX_GATEWAY_API_KEY` |

接口细节见仓库的[网关契约](https://github.com/cocofhu/grasp/blob/main/GATEWAY.md#minimum-compatible-api)。

## 沙箱里要有什么 {#runtime}

- 镜像只包含环境和 `/grasp-bootstrap.sh`（作为入口）。Grasp 在创建请求的环境变量里传 `GRASP_RUNTIME_URL` 和下载鉴权，引导程序下载运行时包并启动；拿不到时容器以 1 退出。
- 运行中的沙箱通过 SSH 更新运行时。退出码 4 表示运行时包需要更新的镜像，所以要**先升级 Grasp 服务端，再换新镜像**。
- 沙箱内部要能访问 `server.mcp_advertise`，用于下载运行时、配置、产物和 MCP 回连。数据通道不能代替这条路由。

## 数据通道 {#data-plane}

SSH、会话、IDE 可以直连，各自有鉴权。Grasp 不在厂商网络里时，网关可以实现可选的 **v2 认证通道**：

- `GET /api/v2/info` 声明协议、端口、profile 和能力；
- `GET /api/v2/sandboxes/{nativeID}/connect/{guestPort}` 升级为 `grasp-tcp-v1`，所有服务都经这条通道转发；
- 中间的反向代理要转发 WebSocket Upgrade 并允许长连接；
- CDP 和 noVNC 保持私有，浏览器仍走 Grasp 的会话鉴权。

协议见[数据通道说明](https://github.com/cocofhu/grasp/blob/main/sandbox-gateway/gateway/docs/API.md#authenticated-tcp-transport-v2)。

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

- 新沙箱用 `default_gateway`（或 `GRASP_SANDBOX_DEFAULT_GATEWAY`）；已有沙箱沿用创建时的连接，工作区不会迁移。
- 连接的 `id` 写进沙箱 ID，是永久的路由键。还有沙箱在用时不要改名或改地址。
- 命名连接默认走 `gateway` transport；key 只留在服务端，不进入浏览器地址或沙箱环境。
- 改连接或默认值后重启 Grasp。

## 验收 {#verify}

```bash
grasp doctor --run-demo
```

它检查网关健康，经 Grasp 正常的运行时注入路径创建沙箱，检查产物隔离，然后清理。之后再用真实会话确认终端、Agent 往返、IDE、预览和删除后的清理；私有网络还要确认 v2 通道。
