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
| Web 界面 | `web/` | 基于 Vue 3 的项目和会话界面。发布镜像由 Grasp 服务直接提供，和 API 共用 `8080` 端口 |
| sandbox-gateway | `sandbox-gateway/gateway/` | 沙箱控制面。创建、停止、启动、重装和删除沙箱，返回各端口地址。每个部署运行一种驱动 |
| 沙箱镜像 | `sandbox-gateway/sandbox/` | 只提供环境：系统软件、Agent CLI、工具链、code-server、sshd、预览栈和启动器 `grasp-bootstrap.sh` |
| 运行时包 | `sandbox-gateway/sandbox/` 下的 `scripts/`、`cmd/`、`internal/`、`web/` | Grasp 在沙箱内的逻辑：`startup.sh`、ACP 桥接服务 `backend`、预览注入等，由 Grasp 服务下发 |

## 控制面内部 {#control-plane}

项目服务管理工作区、逐仓签出与初始化状态。会话服务记录对话以及交接时的来源会话编号。沙箱服务按项目分配运行环境，再为每个会话绑定编码工具、工作目录、凭据和 MCP 令牌。

## 一次助手回合 {#turn}

1. 服务器检查账号、项目与工作区归属，查找请求编号。
2. 新消息和回执一同持久化。会话工作线程按顺序执行，其他会话可同时运行。
3. 编码工具通过独立连接接收消息。MCP 每次调用均检查令牌与工具权限。
4. 回合结果和用量写回各自会话。获授权的 `agent_handoff` 会直接创建独立会话，只把指定的简短任务加入接收方队列，不等待或转发执行结果。

## 网络与连接方向 {#network}

在应用就绪之前就要允许 `/_grasp/runner` 和 `/_grasp/runtime` 升级 WebSocket，保留鉴权和机器标识请求头。Runner 处理沙箱生命周期，Runtime 承载会话、终端、IDE、桌面和应用请求。沙箱还需能访问 `server.mcp_advertise` 以下载运行包并调用工具。

## 资源池与驱动 {#gateways}

Server、Runner 和 Runtime 包使用同一提交构建，首次部署使用独立存储。为每个资源池在 `sandbox.runners` 中填写唯一的 `id` 和 `api_key_env`。默认池 `local` 使用 `GRASP_RUNNER_SECRET`。多个资源池时，使用 `sandbox.default_runner` 指定新建沙箱的资源池。已有项目保持原绑定。

Runner 设置 `GRASP_RUNNER_ID`、`SBGW_API_KEYS` 和 `GRASP_RUNNER_SERVERS`。每个池使用一个至少 32 字节的随机密钥，在 Server 与 Runner 分别注入相同值。Server 的 HTTPS 地址必须同时允许 Runner 与沙箱访问。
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
| 已停止沙箱的工作区归档 | `sandbox_backup.local_dir`，或配置的 S3 兼容存储 |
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
