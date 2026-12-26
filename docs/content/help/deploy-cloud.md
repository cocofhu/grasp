---
title: 接入公有云沙箱
navTitle: 公有云沙箱
description: 使用 E2B 兼容服务或 Runner 驱动接入公有云沙箱，配置多资源池并验证 Runtime 回连。
section: deploy
order: 19
keywords: [AGS, E2B, Runner, Runtime, default_runner]
---

每个资源池部署一个 Runner，由它管理云厂商的沙箱资源。

| 目标服务 | 接入方式 |
| --- | --- |
| E2B Cloud 或 E2B 兼容服务 | 直接使用仓库内置的 E2B 驱动，见 [E2B 部署](/help/deploy-e2b/) |
| 腾讯云 Agent Sandbox（AGS） | 复用 E2B 驱动并配置 `e2b.dialect: tencent-ags`，将镜像发布为沙箱工具，见[接入腾讯云 Agent Sandbox](/help/deploy-ags/) |
| 其他云厂商的沙箱 API | 在 Runner 中增加驱动，将生命周期操作转换为云厂商的 API 请求。 |

## 驱动契约 {#contract}

在 Runner 中保存云厂商凭据与资源标识，确保重启后仍能核对创建进度、查询状态、读取日志、暂停、恢复和释放资源。详见 [Runner 契约](https://github.com/cocofhu/grasp/blob/main/GATEWAY.md)。

## 运行时引导 {#runtime}

Server、Runner 和 Runtime 运行包应使用匹配的版本。镜像通过 `/grasp-bootstrap.sh` 启动。沙箱需要访问 `server.mcp_advertise`，用于引导下载、MCP 调用和产物传输。

## 数据通道 {#data-plane}

Runtime 需访问 `GRASP_RUNNER_SERVERS` 指定的 HTTPS 地址。启动期间就要允许 `/_grasp/runtime` 升级为 WebSocket。会话、IDE、SSH、桌面与应用预览由 Runtime 提供，无需发布沙箱端口。

## 登记多个资源池 {#named-connections}

```yaml
sandbox:
  runners:
    - id: docker-v1
      control_url: http://127.0.0.1:8090
      api_key_env: DOCKER_RUNNER_SECRET
    - id: cloud-v1
      control_url: https://cloud-gateway.example.com
      ca_file: /run/grasp/cloud-ca.pem
      api_key_env: CLOUD_RUNNER_SECRET
  default_runner: cloud-v1
```

在 Server 端设置示例中的两个密钥环境变量。每个 Runner 单独设置内部监听地址 `SBGW_CONTROL_ADDR` 和资源池标识 `GRASP_RUNNER_ID`，将对应密钥写入 `SBGW_API_KEYS`。切换默认值会影响新分配的沙箱，已有沙箱继续使用创建时的资源池。

## 验证 {#verify}

在 Runner 服务环境中执行 `sandbox-gateway -healthcheck`。新建项目并发送消息，打开终端和编辑器，再重启 Runner 验证项目仍可打开。
