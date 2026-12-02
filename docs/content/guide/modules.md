---
title: Grasp 模块架构
navTitle: 模块架构
description: 按代码模块拆解 Web 前端、服务端各层、sandbox-gateway 和沙箱内 backend 的职责与依赖方向。
section: start
order: 45
keywords: [模块, modules, 包, package, server/internal, engine, runtime, sandbox, gateway, driver, backend, ACP, Vue]
---

本页按代码模块介绍 Grasp。整体分工和连接方向见[系统架构](/guide/architecture/)。下图从左到右依次是 Web 前端、服务端的四层、sandbox-gateway 和沙箱内的 backend。实线是调用和依赖方向，虚线是沙箱回连控制面。

![Grasp 模块架构：web/src 经 HTTP 调用服务端入口层；服务端 server/internal 自上而下分为入口与接入、编排与会话、沙箱与工作区、数据与基础四层；沙箱与工作区层调用 sandbox-gateway 的 api、service、driver 和 store，并经 WSP/1 和 SSH 连接沙箱内的 router、handler、service、agents、provider、acp 链路，最终驱动 Agent CLI；沙箱回连编排层的 MCP。](/assets/help/modules-zh.svg)

## 依赖规则 {#rules}

- 服务端按层向下依赖：入口层只解析请求和鉴权，业务规则放在编排层和 `services`；只有沙箱与工作区层直接和网关、沙箱通信。
- 节点类型以 Go 侧的 `nodereg` 为准。`cmd/gen-nodereg` 生成 `web/src/data/nodeManifest.generated.json`，前端画布读这份清单，不另写一套。
- 对话状态以服务端为准。前端只按 `chatsession` 推送的状态绘制，断线重连后从服务端重建，不在页面上猜测回合结果。
- 沙箱 backend 也按层分开：`handler` 不持有队列，`service` 不关心具体 CLI 协议，新增 Agent 传输方式只改 `provider` 一层。

## Web 前端 {#web}

代码在 `web/`，技术栈是 Vue 3、Vue Router、Pinia、vue-i18n、Vue Flow 和 ECharts。

| 目录 | 职责 |
| --- | --- |
| `src/views/` | 路由对应的页面：首页、Solo、工作流列表与编辑器、运行详情与实时视图、门禁收件箱、产物、Agent Studio、沙箱控制台、Token 统计、设置，以及公开审批页和嵌入视图 |
| `src/components/` | 按领域拆分的组件，如 `canvas`（工作流画布）、`run`、`solo`、`chat`、`agent`、`sandbox`、`changes`、`settings`、`shell`（框架与导航）和通用 `ui` |
| `src/lib/` | 非视图逻辑：`api` 封装后端请求，`run`、`inbox`、`chat`、`solo`、`agent`、`workspace` 等按领域放状态和转换函数，`composables` 放可复用的组合式函数 |
| `src/data/` | 节点清单、侧栏和设置导航、MCP 预设等静态数据 |
| `src/liveoverlay/`、`src/pagecontrol/` | 注入到应用预览页的脚本：实时变体覆盖层，以及在用户授权后执行 Agent 页面操作的执行器 |
| `src/router/` | 路由表。公开审批页和嵌入视图标记为无需登录 |
| `src/locales/` | `zh-CN` 与 `en` 文案 |

## 服务端 {#server}

代码在 `server/`，是 Go 服务，HTTP 框架是 Gin，数据访问用 GORM。代码在 `server/internal/` 下，按下面四层组织。

### 入口与接入层 {#server-entry}

| 包 | 职责 |
| --- | --- |
| `router` | 注册所有 HTTP 路由：`/api` 会话接口、`/v1` 外部接口、`/mcp/runs/:runId`，以及沙箱代理和公开审批路由 |
| `handlers` | REST 与 WebSocket 处理函数，将服务层与工作流引擎暴露为 HTTP/WebSocket 接口，返回结构与前端类型对齐 |
| `auth`、`auth/apikey` | 数据库账号、安装码与服务端会话；`/v1` 使用的工作流 API Key 鉴权 |
| `gateshare` | 门禁的公开分享链接：权限预设（回复、取消、决定、实时）、一次性随机数、预览票据和公开事件流 |
| `embed` | 预览页聊天抽屉的凭证：一次性、短时有效的票据，只能从 Grasp 源换成绑定到单个运行节点的会话 |
| `sshgateway` | 本地 IDE 的 SSH 入口，按 `sbx-<id>` 用户名选择沙箱，用登记的公钥认证 |
| `browser` | 沙箱桌面预览：连接沙箱的 CDP（`9222`）做页面选取和导航，把 websockify（`6080`）的画面经 noVNC 推给界面 |
| `previewexpose` | 按网关连接决定应用预览怎样暴露给浏览器：直连、通配子域名反向代理或关闭 |
| `pagebridge` | 把 Agent 发出的页面操作转给用户打开的预览抽屉，并把结果带回。命令只发给发起这一轮的用户 |

### 编排与会话层 {#server-orchestration}

| 包 | 职责 |
| --- | --- |
| `engine` | 工作流有限状态机：执行节点，计算 `when` 条件，保存每个节点的执行记录和运行轨迹，失败时回滚到检查点并带上错误上下文 |
| `nodereg` | 节点类型与 Agent 产物结构的唯一来源：每种节点怎样执行，每种产物怎样渲染，哪些产物带通过或失败的结论 |
| `chatsession` | 各处 Agent 对话共用的控制器：待执行回合队列、单一执行者、取消机制以及客户端重连重建所需的控制帧。浏览器断开不会导致回合失败 |
| `handoff` | 原生会话丢失、续接点失效或上下文被压缩时，把已保存的对话交给新的 Agent 会话。受 Token 预算限制，放不下的部分会明确列出 |
| `chatcmd` | 平台提供的 Agent 对话命令 |
| `runtime` | 执行 Agent 节点：按 Agent 配置的 `acpBackend` 选择后端，所有后端共用同一套 ACP 执行链路 |
| `modelrouting` | 与编码工具无关的模型连接和绑定。不负责保存密钥，也不执行 CLI |
| `clicatalog`、`opencodecatalog`、`codexoauth` | 模型选择辅助：各 CLI 的常用模型清单、从 models.dev 读取的 OpenCode 目录、Codex 的 ChatGPT 登录与刷新 |
| `mcp` | 内置 `grasp-tool` MCP 服务。每次运行或会话有独立端点和令牌，读写都限定在该运行的命名空间内 |

### 沙箱与工作区层 {#server-sandbox}

| 包 | 职责 |
| --- | --- |
| `sandbox` | 控制面与沙箱之间的全部交互，见下表 |
| `workspacechanges` | Solo 和工作流运行工作区的只读视图，提供「更改」面板的分支、增删行和逐文件差异 |
| `solobackup` | 已停止沙箱的工作区归档存储，配置了 S3 兼容存储时用对象存储，否则用本地目录 |

`sandbox` 包内部的主要部分：

| 文件 | 作用 |
| --- | --- |
| `manager.go` | `Manager` 通过 sandbox-gateway 创建和销毁沙箱，定义沙箱规格、仓库和 Git 凭据 |
| `gateway.go`、`gateway_connections.go` | 网关客户端和命名连接。已有沙箱的 ID 记录所属连接，修改默认网关不会改变它们的绑定 |
| `gateway_bridge.go` | `gateway` 传输模式下的本地监听器，让现有的 HTTP、WebSocket 和 SSH 调用经网关的 v2 通道到达沙箱 |
| `acp*.go` | WSP/1 会话客户端：发起回合、在回合中插入引导消息、重启后重新接上进行中的回合，识别连接中断和 Agent 长时间无响应 |
| `ssh.go`、`runtime_ensure.go` | SSH 连接；检查运行中的沙箱的运行时包版本，不一致时推送并按需重启服务 |
| `confighome*.go`、`inject_bundle.go` | 为所选 CLI 生成配置目录（MCP、规则、技能等），打成短时可下载的配置包供沙箱启动时注入 |
| `workspace_archive.go` | 以 gzip tar 流式归档和恢复工作区，排除可重建的依赖和缓存目录 |
| `idle_activity.go`、`memory_trim.go` | 判断沙箱内是否仍有模型回合在执行，用于空闲回收；E2B 空闲内存归还 |
| `reprime.go` | 在运行中的共享沙箱上按新规格重新初始化环境 |

### 数据与基础层 {#server-foundation}

| 包 | 职责 |
| --- | --- |
| `services` | 处理函数与数据库、引擎之间的查询和持久化封装，按业务领域（如沙箱、Solo、工作流等）拆分文件 |
| `models` | GORM 数据模型：智能体配置、工作流图、对话、产物交付、门禁分享、模型连接、SSH 公钥、Token 用量等 |
| `database` | 打开配置的数据库（SQLite、MySQL 或 PostgreSQL），执行迁移，初始化唯一的工作区 |
| `filestore`、`blob` | 数据库之外的文件存储。`filestore` 管理按内容寻址的引用；`blob` 保存附件并提供 `blob:{id}` 引用。引用本身不是授权凭证 |
| `crypto`、`envauth` | 凭据加密存储，主密钥来自 `security.secrets_key`；各编码工具对应的凭据环境变量名 |
| `tokenledger` | 只追加的 Token 用量账本，统计页、看板和顶栏都从这里读取 |
| `config` | 单个 YAML 配置文件，支持热加载。优先级是环境变量、配置文件、代码默认值 |
| `logging`、`shutdown`、`textutil`、`version` | 单行 JSON 日志；Kubernetes 收到 SIGTERM 时的排空状态；脱敏与截断；版本号 |

### 命令 {#server-commands}

| 命令 | 作用 |
| --- | --- |
| `cmd/server` | 主服务 |
| `cmd/doctor` | 健康检查，发布栈的容器健康检查调用它 |
| `cmd/migrate-files` | 把旧数据里的文件内容迁出数据库并校验，可中断后继续 |
| `cmd/gen-configdoc` | 从配置定义生成 `CONFIGURATION.md`，CI 检查是否同步 |
| `cmd/gen-nodereg` | 从 `nodereg` 生成前端节点清单 |
| `cmd/acpsmoke` | 手动测试沙箱 ACP 客户端 |

## sandbox-gateway {#gateway}

代码在 `sandbox-gateway/gateway/`，是独立的 Go 服务，也使用 Gin 和 GORM。每个部署只加载一种驱动。

| 包 | 职责 |
| --- | --- |
| `api` | 路由、Bearer key 中间件和处理函数。`connect.go` 实现带鉴权的 v2 TCP 数据通道 |
| `service` | 沙箱生命周期：创建、停止、启动、重装、销毁。启动时对账已有沙箱；建立数据连接时重新解析当前端点，不依赖保存过的地址 |
| `driver` | `Driver` 接口（创建、启动、停止、销毁、重装、查询等）及 `docker`、`kubernetes`、`e2b` 三种实现，另有测试用的 `fake` |
| `store`、`database`、`models` | 沙箱记录和创建规格。数据库默认 SQLite，也支持 MySQL 和 PostgreSQL |
| `config` | 配置文件、环境变量、资源默认值与校验 |

配置项见[网关参数](/help/gateway-reference/)，接口定义见 [Sandbox Gateway API](https://github.com/cocofhu/grasp/blob/main/sandbox-gateway/gateway/docs/API.md)。

## 沙箱内 backend 与运行时 {#sandbox}

代码位于 `sandbox-gateway/sandbox/`，相关 Go 程序随运行时包下发。`cmd/backend` 是监听 `8765` 端口的 ACP 桥接服务；`cmd/preview-inject` 是直连预览的 HTML 注入进程；`cmd/desktop` 用于桌面镜像。

`backend` 从上到下的调用链：

| 包 | 职责 |
| --- | --- |
| `router` | 注册路由、静态资源和中间件，负责启动与优雅退出 |
| `handler` | HTTP 与 WebSocket 适配：解析请求、调用 `service`、写响应 |
| `service` | 应用层：回合队列、广播、权限请求和用户时间线 |
| `agents` | 按 `AGENT_PROVIDER` 选定当前编码工具，是选型的唯一入口 |
| `provider` | 与传输方式无关的 Agent 会话抽象：常驻 CLI 用 stdio 上的 JSON-RPC，其他 CLI 每轮启动进程再续接 |
| `acp` | 与 Agent 进程的 ACP 通信、终端和内建处理 |

并列的辅助包：

| 包 | 职责 |
| --- | --- |
| `auth` | 会话口令与登录 cookie |
| `previewinject` | 改写预览页 HTML，加载选取脚本，不需要修改应用 |
| `desktop` | 桌面镜像的模式检测、应用目录、控制权状态、启动台和桌面 MCP |
| `vncws` | 桌面镜像在 `6080` 上的 WebSocket 前端，转发 VNC 画面和声音 |

启动脚本在 `scripts/`：`grasp-bootstrap.sh` 打进镜像，负责下载和安装运行时包；`startup.sh`、`services.sh`、`vnc-preview.sh` 等进运行时包，负责注入配置、克隆仓库和启停服务。镜像和运行时包的分工见[系统架构](/guide/architecture/#runtime-bundle)。
