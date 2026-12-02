---
title: Grasp 系统架构
navTitle: 系统架构
description: 控制面、沙箱网关、沙箱和浏览器各自负责什么，数据怎样在它们之间流动。
section: start
order: 40
keywords: [架构, architecture, 控制面, sandbox-gateway, 沙箱, WSP, ACP, MCP, 运行时包, 网络]
---

Grasp 由三层组成：**Grasp 控制面**负责界面、编排与数据持久化；**sandbox-gateway** 负责创建和回收沙箱；**沙箱**负责运行 Agent CLI 与开发环境。用户仅访问控制面，IDE、应用预览和远程桌面均经由控制面代理转发。各代码包的详细职责见[模块架构](/guide/modules/)。

![Grasp 系统架构：浏览器、本地 IDE 和外部系统连接 Grasp 控制面；控制面通过各驱动的 sandbox-gateway 管理沙箱，并直接或经认证通道连接沙箱内的服务；沙箱通过 mcp_advertise 回连控制面。](/assets/help/architecture-zh.svg)

## 组件 {#components}

| 组件 | 代码位置 | 职责 |
| --- | --- | --- |
| Web 界面 | `web/` | Vue 3 与 Vue Flow 画布。发布镜像由 Grasp 服务直接提供，和 API 共用 `8080` 端口 |
| Grasp 服务 | `server/` | Go 服务。提供 REST 与 WebSocket API、工作流引擎、会话控制、Artifact MCP、浏览器代理和 SSH 网关 |
| sandbox-gateway | `sandbox-gateway/gateway/` | 沙箱控制面。创建、停止、启动、重装和删除沙箱，返回各端口地址。每个部署运行一种驱动 |
| 沙箱镜像 | `sandbox-gateway/sandbox/` | 只提供环境：系统软件、Agent CLI、工具链、code-server、sshd、预览栈和启动器 `grasp-bootstrap.sh` |
| 运行时包 | `sandbox-gateway/sandbox/` 下的 `scripts/`、`cmd/`、`internal/`、`web/` | Grasp 在沙箱内的逻辑：`startup.sh`、ACP 桥接服务 `backend`、预览注入等，由 Grasp 服务下发 |

## 控制面内部 {#control-plane}

- **工作流引擎**把工作流当作有限状态机执行：节点是状态，`success`、`failure`、`rollback` 边是跳转。引擎计算 `when` 条件，持久化每个节点的执行记录和运行轨迹，失败回滚时恢复检查点保存的变量并带上错误上下文。见[工作流](/guide/workflows/)。
- **会话控制**为每个对话维护一个待执行回合的队列，由单一执行者按顺序处理。浏览器断开不会让回合失败，重新连接后按服务端的对话状态重建界面。各处的 Agent 对话共用这套机制。
- **Agent 执行**按 Agent 绑定的模型组选择编码工具、凭据与模型，随后在沙箱内启动对应 CLI。见[模型组与智能体](/help/agents-models/)。
- **Artifact MCP** 是内置的 `grasp-tool` 工具服务。每次运行或会话有独立的端点和令牌，令牌只在所属运行存续期间有效，一次运行读不到另一次运行的产物。
- **浏览器代理**把沙箱里的服务转给已登录的用户：`/sandbox/:id/` 是 code-server，代理会自动登录；`/sandbox-bridge/:id/` 是 Agent 会话；`/preview/...` 是应用预览；`/sandbox-vnc/:id/ws` 是沙箱桌面。
- **SSH 网关**让本地 IDE 用登记的公钥连进沙箱，见[本地 IDE](/help/local-ide/)。
- **外部 API** `/v1` 使用工作流 API Key，可以启动运行、查询状态、下载产物和取消运行，和浏览器登录会话分开鉴权。

## 一次 Agent 回合 {#turn}

![动画：一次 Agent 回合的六步，依次是发起请求、创建沙箱、启动环境、发起回合、回连 MCP、推送结果。](/assets/help/video/turn-zh.mp4)

1. 用户在 Solo 发消息，或工作流走到 Agent 节点。
2. 没有可用沙箱时，Grasp 调用网关的 `POST /api/v1/sandboxes` 创建一个，并传入运行时包地址 `GRASP_RUNTIME_URL` 等环境变量。镜像或模板由网关决定。
3. 沙箱启动后，`grasp-bootstrap.sh` 下载并校验运行时包，再执行 `startup.sh`：注入凭据和配置、克隆仓库，然后启动 `backend`、code-server、sshd 和预览栈。
4. Grasp 连接沙箱的会话端点（WSP/1 协议，默认 `8765`）并发起回合。`backend` 通过 ACP 驱动所选 CLI：常驻 CLI 走 stdio 上的 JSON-RPC，其他 CLI 每轮启动进程并续接上一轮。
5. Agent 运行时，通过注入的 `mcp.json` 回连 Grasp 的 Artifact MCP，提交产物、发起提问卡片、登记预览；通过 `chrome-devtools` MCP 操作沙箱里的浏览器。
6. 事件流回 Grasp，持久化后推送到浏览器，Token 用量写入账本。
7. 需要展示工作区改动时，Grasp 经 SSH 在沙箱里运行 git 计算差异。沙箱和网关都不提供改动接口。

## 网络与连接方向 {#network}

![动画：direct 模式下 Grasp 直连沙箱端点；gateway 模式下所有数据经网关的 v2 认证通道。](/assets/help/video/transport-zh.mp4)

| 方向 | 用途 | 说明 |
| --- | --- | --- |
| 浏览器 → Grasp | 界面、API、IDE、预览、桌面 | 浏览器只需访问 `server.public_advertise` |
| 本地 IDE → Grasp | SSH 网关，默认 `2222` | 网关以 root 连到沙箱的 sshd |
| Grasp → 网关 | 生命周期 API `/api/v1` | 配置了 `auth.apiKeys` 时使用 Bearer key |
| Grasp → 沙箱 | SSH `22`、会话 `8765`、code-server `8744`、CDP `9222`、noVNC `6080` | `direct` 直连网关返回的端点；`gateway` 经网关的 v2 认证 TCP 通道 |
| 沙箱 → Grasp | 运行时包、配置包、MCP、回调 | 访问 `server.mcp_advertise`，必须从沙箱内可达，数据通道不替代这条路径 |

CDP 和 noVNC 没有应用层鉴权，只在容器网络或集群内部可达，不映射到宿主或负载均衡。用户始终经 Grasp 的代理访问桌面。网关部署在其他网络时，开启 `gateway` 传输，Grasp 就不需要直接访问沙箱端点。

## 多网关与多种后端 {#gateways}

每个 sandbox-gateway 部署只运行一种驱动：`docker`、`kubernetes` 或 `e2b`。同一个 Grasp 可以在 `sandbox.gateways` 里登记多个命名连接，`sandbox.default_gateway` 决定新沙箱用哪一个，已有沙箱保留创建时的绑定。接入其他云厂商时，实现一个满足最小网关契约的适配网关即可。见[网关与预览](/help/gateway/)。

不同驱动的停止语义不同。Docker 和 Kubernetes 是冷停止：Grasp 先保存并校验工作区归档，网关再删除容器或 Pod，下次启动时重建并恢复归档。E2B 用原生快照暂停，恢复时保留进程内存。见[沙箱生命周期](/help/sandbox-lifecycle/)。

## 镜像与运行时包 {#runtime-bundle}

镜像只放环境，Grasp 的逻辑放在运行时包里，随 Grasp 服务一起发布：

- **新沙箱**在创建时按 `GRASP_RUNTIME_URL` 下载运行时包。没有这个地址时容器直接退出，所以镜像不能脱离 Grasp 单独运行。
- **运行中的沙箱**在每次被使用时比对版本，不一致就经 SSH 推送新包，并在空闲时重启 `backend`。凭据、克隆仓库这类只在启动时执行一次的步骤不会重跑，相关改动只对新沙箱生效。
- **兼容性**由镜像能力等级 `IMAGE_LEVEL` 保证。运行时包声明所需的最低等级，镜像不够时启动失败并提示重建镜像。

因此，只有系统软件、Agent CLI、工具链、code-server 或 sshd 变化时才需要更新镜像。升级时先升级 Grasp 服务，再升级沙箱镜像。

## 数据存放 {#data}

| 数据 | 位置 |
| --- | --- |
| 工作流、运行、对话、产物记录、账号会话、加密后的凭据 | Grasp 数据库：`database.driver` 支持 SQLite、MySQL、PostgreSQL |
| 凭据加密主密钥 | `security.secrets_key`。更换后已有凭据无法解密 |
| 附件与产物文件 | `storage.blobs_root` |
| 已停止沙箱的工作区归档 | `solo_backup.local_dir`，或配置的 S3 兼容存储 |
| 智能体配置 | `engine.profiles_root` |
| 沙箱记录与创建规格 | 网关自己的数据库，Docker 示例为 `gateway.db` |
| 工作区文件与未提交的改动 | 沙箱内。停止时进入归档或快照 |

备份时把 Grasp 数据库、加密主密钥和 `storage.blobs_root` 一起备份。完整配置见[部署配置](/help/configuration/)。

## 安全边界 {#security}

- 凭据加密存放在 Grasp 数据库，只在需要时注入沙箱。每个仓库可以使用独立的 Git 凭据。
- 沙箱内的服务各自鉴权：会话端点有口令，code-server 和 SSH 使用沙箱密码或密钥。打开 IDE 时由 Grasp 代理自动登录 code-server，浏览器看不到沙箱密码。
- Artifact MCP 按运行隔离令牌；预览页面操作仅路由给发起本轮对话的用户。
- 平台持有沙箱的 root 权限。SSH 网关会终结并重新建立连接，安全边界与平台本身一致。
- 预览链接本身就是访问凭证，分享前确认对方可以看到这些内容。
