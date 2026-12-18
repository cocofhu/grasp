---
title: Grasp 系统架构
navTitle: 系统架构
description: 控制面、沙箱网关、沙箱和浏览器各自负责什么，数据怎样在它们之间流动。
section: start
order: 40
keywords: [架构, architecture, 控制面, sandbox-gateway, 沙箱, WSP, ACP, MCP, 运行时包, 网络]
---

Grasp 由三层组成：**Grasp 控制面**负责界面、编排与数据持久化；**sandbox-gateway** 负责创建和回收沙箱；**沙箱**负责运行 Agent CLI 与开发环境。用户仅访问控制面，IDE、应用预览和远程桌面均经由控制面代理转发。各代码包的详细职责见[模块架构](/guide/modules/)。


## 组件 {#components}

| 组件 | 代码位置 | 职责 |
| --- | --- | --- |
| Web 界面 | `web/` | Vue 3 与 Vue Flow 画布。发布镜像由 Grasp 服务直接提供，和 API 共用 `8080` 端口 |
| sandbox-gateway | `sandbox-gateway/gateway/` | 沙箱控制面。创建、停止、启动、重装和删除沙箱，返回各端口地址。每个部署运行一种驱动 |
| 沙箱镜像 | `sandbox-gateway/sandbox/` | 只提供环境：系统软件、Agent CLI、工具链、code-server、sshd、预览栈和启动器 `grasp-bootstrap.sh` |
| 运行时包 | `sandbox-gateway/sandbox/` 下的 `scripts/`、`cmd/`、`internal/`、`web/` | Grasp 在沙箱内的逻辑：`startup.sh`、ACP 桥接服务 `backend`、预览注入等，由 Grasp 服务下发 |

## 控制面内部 {#control-plane}

文件夹服务管理工作区、逐仓签出与初始化状态。会话服务记录对话以及交接时的来源会话编号。沙箱服务按文件夹分配运行环境，再为每个会话绑定编码工具、工作目录、凭据和 MCP 令牌。

## 一次助手回合 {#turn}

1. 服务器检查账号、文件夹与工作区归属，查找请求编号。
2. 新消息和回执一同持久化。会话工作线程按顺序执行，其他会话可同时运行。
3. 编码工具通过独立连接接收消息。MCP 每次调用均检查令牌与工具权限。
4. 回合结果和用量写回各自会话。获授权的 `agent_handoff` 会直接创建独立会话，只把指定的简短任务加入接收方队列，不等待或转发执行结果。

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
