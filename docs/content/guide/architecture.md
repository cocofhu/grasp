---
title: Grasp 系统架构
navTitle: 系统架构
description: 浏览器、Grasp 服务端、Runner 和项目 Runtime 各自负责什么，如何通信。
section: start
order: 40
keywords: [架构, architecture, 控制面, sandbox-gateway, 沙箱, WSP, ACP, MCP, 运行时包, 网络]
---

**Grasp 服务端**负责界面、编排与数据持久化。**Runner** 管理沙箱资源。每个沙箱内的 **Runtime** 单独连接 Grasp，传输会话、IDE、应用预览与远程桌面的数据。各代码包的详细职责见[模块架构](/guide/modules/)。


## 组件 {#components}

| 组件 | 代码位置 | 职责 |
| --- | --- | --- |
| Web 界面 | `web/` | 基于 Vue 3 的项目和会话界面。发布镜像由 Grasp 服务直接提供，和 API 共用 `8080` 端口 |
| Runner | `sandbox-gateway/gateway/` | 创建、停止、恢复和删除沙箱，每个资源池使用一种驱动 |
| 沙箱镜像 | `sandbox-gateway/sandbox/` | 只提供环境：系统软件、Agent CLI、工具链、code-server、sshd、预览栈和启动器 `grasp-bootstrap.sh` |
| 运行时包 | `sandbox-gateway/sandbox/` | Grasp 下发启动脚本、Agent 桥接服务，以及连接项目与 Grasp 的 Runtime |

## 控制面内部 {#control-plane}

项目服务管理工作区、逐仓签出与初始化状态。会话服务记录对话以及交接时的来源会话编号。沙箱服务按项目分配运行环境，再为每个会话绑定编码工具、工作目录、凭据和 MCP 令牌。

## 一次助手回合 {#turn}

1. 服务器检查账号、项目与工作区归属，查找请求编号。
2. 新消息和回执一同持久化。会话工作线程按顺序执行，其他会话可同时运行。
3. 编码工具通过独立连接接收消息。MCP 每次调用均检查令牌与工具权限。
4. 回合结果和用量写回各自会话。获授权的 `agent_handoff` 会直接创建独立会话，只把指定的简短任务加入接收方队列，不等待或转发执行结果。

## 网络与连接方向 {#network}

Server 通过 HTTP(S) 调用各池的内部 Gateway。请保留 `/_grasp/runtime` 的 WebSocket 升级、鉴权和身份请求头，供沙箱 Runtime 回连。沙箱还需能访问 `server.mcp_advertise` 以下载运行包并调用工具。

## 资源池与驱动 {#gateways}

使用同一提交构建 Server、Gateway 和 Runtime 包。为 `sandbox.runners` 中的每个池填写唯一的 `id`、HTTP(S) 控制地址 `control_url` 和独立密钥的环境变量名 `api_key_env`。HTTPS 默认使用系统根证书校验主机名，可通过 `ca_file` 为该池指定独立的 PEM 信任根。多池时必须设置 `sandbox.default_runner`，供未指定池的新分配使用。已有项目保留原绑定。

Runner 设置内部 HTTP 监听地址 `SBGW_CONTROL_ADDR`、`GRASP_RUNNER_ID`、`SBGW_API_KEYS` 和 `GRASP_RUNNER_SERVERS`。每个池使用一个至少 32 字节的随机密钥，在 Server 与 Runner 分别注入相同值。Server 的 HTTPS 地址必须允许沙箱访问。

任一已配置的 Runner 通过能力探测后，Server 即可启动对账。离线池中的沙箱显示状态未知，其他池继续服务已有项目。默认池离线时，新建项目环境会失败，请在该池恢复后重试。尚未确认的创建请求仍占用配额，直到找到对应实例或所有资源池都返回完整清单。

## 镜像与运行时包 {#runtime-bundle}

镜像只放环境，Grasp 的逻辑放在运行时包里，随 Grasp 服务一起发布：

- **新沙箱**在创建时按 `GRASP_RUNTIME_URL` 下载运行时包。没有这个地址时容器直接退出，所以镜像不能脱离 Grasp 单独运行。
- **运行中的沙箱**保留已安装的 Runtime。要加载新包，请新建或冷重建沙箱。恢复 E2B 快照时可能仍使用保存快照时的版本。
- **兼容性**由镜像能力等级 `IMAGE_LEVEL` 保证。运行时包声明所需的最低等级，镜像不够时启动失败并提示重建镜像。

Server、Runner 和运行时包应使用同一提交构建。系统软件、Agent CLI、工具链、code-server、sshd 或引导脚本变化时，请同步更新镜像。

## 数据存放 {#data}

| 数据 | 位置 |
| --- | --- |
| 部署密钥 | Secret 注入的主密钥和 SSH 私钥 |
| 消息、附件、产物和工作区变更 | S3 |
| 停止沙箱时的恢复点 | S3 归档或 E2B 平台快照 |
| 智能体、共享配置与 Git 版本 | S3 快照，数据库记录当前版本 |
| 沙箱记录与创建规格 | Runner 独立的数据库，Docker 示例为 `grasp_gateway` |
| 工作区文件与未提交的改动 | 沙箱内。停止时进入归档或快照 |

按同一恢复点备份数据库、S3 对象和密钥。详见[存储与备份](/help/storage/)。

## 安全边界 {#security}

- 凭据加密存放在 Grasp 数据库，只在需要时注入沙箱。每个仓库可以使用独立的 Git 凭据。
- 沙箱内的服务各自鉴权：会话端点有口令，code-server 和 SSH 使用沙箱密码或密钥。打开 IDE 时由 Grasp 代理自动登录 code-server，浏览器看不到沙箱密码。
- Artifact MCP 按运行隔离令牌；预览页面操作仅路由给发起本轮对话的用户。
- 平台持有沙箱的 root 权限。SSH 网关会终结并重新建立连接，安全边界与平台本身一致。
- 预览链接本身就是访问凭证，分享前确认对方可以看到这些内容。
