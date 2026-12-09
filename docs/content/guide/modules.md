---
title: Grasp 模块架构
navTitle: 模块架构
description: 按代码模块拆解 Web 前端、服务端各层、sandbox-gateway 和沙箱内 backend 的职责与依赖方向。
section: start
order: 45
keywords: [模块, modules, 包, package, server/internal, engine, runtime, sandbox, gateway, driver, backend, ACP, Vue]
---

本页按代码模块介绍 Grasp。整体连接方向见[系统架构](/guide/architecture/)。下图按请求到达沙箱的调用路径分组，实线表示调用，虚线表示沙箱回连控制面。服务端代码的模块归属及分层以 `server/modules/` 中各模块的清单和 `server/architecture.json` 为准。

![Web 前端经 HTTP 连接服务端，服务端通过 sandbox-gateway、WSP/1 和 SSH 调用沙箱内的 backend，沙箱回连服务端的 MCP。](/assets/help/modules-zh.svg)

## 依赖规则 {#rules}

- 服务端按平台、领域、编排、入口、组合根逐层向上组织。依赖向下，同层依赖也在 `server/modules/<模块>.json` 的 `deps` 中声明。领域模块管理自己的表和业务规则，编排模块负责跨模块用例，入口负责请求解析、鉴权与协议转换。`testkit` 仅供测试使用。
- 节点类型以 Go 侧的 `nodereg` 为准。`cmd/gen-nodereg` 生成 `web/src/data/nodeManifest.generated.json`，前端画布读这份清单，不另写一套。
- 对话状态以服务端为准。前端只按 `chatsession` 推送的状态绘制，断线重连后从服务端重建，不在页面上猜测回合结果。
- 沙箱 backend 也按层分开：`handler` 不持有队列，`service` 不关心具体 CLI 协议，新增 Agent 传输方式只改 `provider` 一层。

`server/internal/archguard` 读取 `server/modules/` 中每个模块的清单和 `server/architecture.json`。存量白名单的每项都记录保留原因和清理它的 issue，条目失效时要删除。

| # | 检查 | 约束 |
| --- | --- | --- |
| 1 | 归属完整 | 每个非测试 Go 文件和 `serverschema.Tables()` 注册的每张表只归到一个模块，清单路径和表必须存在。 |
| 2 | 层级方向 | 按被引用对象的声明文件判定跨模块依赖，低层不得依赖高层，生产代码不得引用 `testkit`。 |
| 3 | 声明依赖与无环 | 对平台层以上的模块依赖必须登记，登记的依赖必须在生产代码中实际使用。领域模块之间、编排模块之间都不能形成依赖环。 |
| 4 | 表归属 | 只有所有者可以直接使用表类型或在 GORM `Table(...)` 调用中使用表名。 |
| 5 | 事务边界（#1474） | 跨模块事务由编排层的工作单元负责，登记在 `unitsOfWork`，通过同一个事务调用各模块的 API。 |
| 6 | 包大小 | 一个 Go 包最多 6,000 行非测试代码，已有的大包按白名单保留当前上限。 |
| 7 | 契约宽度（#1469） | 模块 `api` 包最多导出 40 个标识符。 |
| 8 | 扩展点（#1491） | 提供者只依赖本扩展点的定义和平台层。只有组合根和所属模块可以导入提供者，登记只放在组合根或所属模块的 `module.go`。 |
| 9 | 只通过 `api` 调用（#1653） | 组合根和测试支撑以外的模块，引用领域模块时只能使用对方的 `api` 包。存量引用登记在白名单中，只减不增。 |
| 10 | 原始连接（#1653） | `internal/database` 以外不得新增 `database.Handle.Connection()` 调用，加入调用方事务时使用 `Handle.For(ctx)`。存量调用登记在白名单中。 |

事务检查从 GORM 闭包的表类型参数、表结构字面量、`Table` 的表名，以及传给其他模块的事务对象或 `database.WithTx` 上下文确定参与模块。模块内部存储通过 `database.Handle` 获取调用方事务。检查有两个盲区：它不会展开同模块辅助函数，也不会解析 `Exec` 或 `Raw` 中的 SQL 表名。读取调用方传入的结构体字段不会增加参与模块。

表归属检查识别 Go 类型及 GORM `Table(...)` 的常量表名。原生 SQL `Exec`、`Raw` 中的表名需要在审阅时核对。

这些边界由守卫检查，不由编译器保证。目前还有三处与规则不一致，新代码不要沿用：

- 跨模块调用应通过对方的 `api` 包，但仍有存量代码直接引用其他模块的实现包。
- `database.Handle.Connection()` 返回不加入调用方事务的原始连接，仍有存量调用。需要加入事务时使用 `Handle.For(ctx)`。
- `api` 包的类型按与传输方式无关的原则设计，但还没有测试验证它们能经 JSON 往返。

### HTTP 契约 {#http-contract}

模块可通过 `server/modules/<模块>.json` 的 `routes` 声明负责的 HTTP 路径前缀，例如 `/api/artifacts` 或 `/api/runs/:id/artifacts`。路由守卫按路径段选择最长的匹配前缀，并要求每条实际注册的路由都有唯一归属。`server/openapi/paths/<模块>.yaml` 中每个 operation 的 tag 使用对应的模块名（文件名即模块名），Gin 参数（如 `:id`）在规范中写为 `{id}`。

新增路由时一并补齐 OpenAPI。随模块迁移补齐既有接口时，删除 `server/internal/router/route_allowlist.json` 中对应的条目。WebSocket 帧和 SSE 事件继续由 JSON 快照固定。

### 能力扩展点 {#seams}

模块可用扩展点组织同一能力的多个实现。**定义**声明接口、DTO 和错误码，能力方法的第一个参数为 `context.Context`，并使用与模块 `api` 一致的传输无关类型。**提供者**各有自己的实现包，只依赖本扩展点的定义和平台层。**使用方**只依赖定义，通过接口调用能力。

定义包提供按具名字符串类型登记的 `Registry`。在组合根或所属模块的 `module.go` 普通函数中显式调用 `Registry.Register`，由编译链接确定可用实现。archguard 会报告 `init()` 中的登记。使用原有配置项和默认值选择提供者，无选择配置的能力继续显式装配。守卫按定义包的 Go 类型识别源码中对 `Registry.Register` 的直接使用，并报告 `init()` 与包级初始化中的使用。

在 `server/architecture.json` 的 `seams` 对象中，以扩展点名称为键登记 `definition`、`providers` 和原有配置项 `config`。包目录相对于 `server/`，所属模块由 `definition` 的归属确定。到定义包读取 `SEAM.md`，其中列有提供者、调用方、配置、契约测试和新增实现的步骤。

每个提供者都调用 `<扩展点>test.RunContractTests(t, newProvider)`，另设测试核对所有已登记名称均有对应的契约测试。尚未迁移的能力可从下表给出的现有入口查找，定义包就位后按其 `SEAM.md` 操作。参见 [SEAM.md 模板](https://github.com/cocofhu/grasp/blob/main/docs/dev/seam-template.md)及 [formatter 最小示例](https://github.com/cocofhu/grasp/blob/main/server/internal/archguard/testdata/seam/internal/formatter/api/SEAM.md)。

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

`server/` 使用 Gin 处理 HTTP 请求，通过 GORM 访问数据库。`cmd/server` 是组合根，负责以下各层的装配。`server/modules/` 记录各模块的目录归属和允许依赖。

### 入口与接入层 {#server-entry}

| 包 | 职责 |
| --- | --- |
| `router` | 注册所有 HTTP 路由：`/api` 会话接口、`/v1` 外部接口、`/mcp/runs/:runId`，以及沙箱代理和公开审批路由 |
| `handlers` | REST 与 WebSocket 处理函数，将服务层与工作流引擎暴露为 HTTP/WebSocket 接口，返回结构与前端类型对齐 |
| `sshgateway` | 本地 IDE 的 SSH 入口，按 `sbx-<id>` 用户名选择沙箱，用登记的公钥认证 |
| `browser` | 沙箱桌面预览：连接沙箱的 CDP（`9222`）做页面选取和导航，把 websockify（`6080`）的画面经 noVNC 推给界面 |

### 编排与会话层 {#server-orchestration}

| 包 | 职责 |
| --- | --- |
| `engine` | 工作流有限状态机：执行节点，计算 `when` 条件，保存每个节点的执行记录和运行轨迹，失败时回滚到检查点并带上错误上下文 |
| `nodereg` | 节点类型与 Agent 产物结构的唯一来源：每种节点怎样执行，每种产物怎样渲染，哪些产物带通过或失败的结论 |
| `chatsession` | 各处 Agent 对话共用的控制器：待执行回合队列、单一执行者、取消机制以及客户端重连重建所需的控制帧。浏览器断开不会导致回合失败 |
| `handoff` | 原生会话丢失、续接点失效或上下文被压缩时，把已保存的对话交给新的 Agent 会话。受 Token 预算限制，放不下的部分会明确列出 |
| `chatcmd` | 平台提供的 Agent 对话命令 |
| `runtime` | 执行 Agent 节点：按 Agent 配置的 `acpBackend` 选择后端，所有后端共用同一套 ACP 执行链路 |
| `sandboxops` | 将 Runtime 的工作流沙箱操作接到 Sandbox 服务，并读取实时或归档沙箱日志 |
| `mcp` | 内置 `grasp-tool` MCP 服务。每次运行或会话有独立端点和令牌，读写都限定在该运行的命名空间内 |
| `pagebridge` | 在 Agent 回合与用户预览之间转发页面操作，维护进程内状态。命令只发给发起这一轮的用户 |
| `soloflow` | `services/sandbox_solo*.go` 中 Solo 专用的沙箱会话编排 |
| `reference` | `services/solo_reference*.go` 中跨会话、产物与凭据的 @ 引用查询 |
| `inbox`、`reporting`、`history`、`onboarding` | `services` 中的收件箱、看板与 Token 统计、对话历史及初始化用例 |

### 领域层 {#server-domain}

| 模块与当前位置 | 职责 |
| --- | --- |
| `identity`（`auth`、`auth/apikey`、`services`） | 安装、账号、会话、工作流 API Key 和 SSH 公钥 |
| `share`（`gateshare`、`embed`） | 公开门禁链接、一次性随机数、预览票据及嵌入视图的会话 |
| `modelconfig`（`modelrouting`、`services`）、`credential`（`services`） | 模型连接、绑定与路由；模型 API、Git、MCP 与工具共用的密钥库 |
| `workflow`、`run`（`services`） | 工作流定义和版本，以及运行、节点记录、门禁和对话 |
| `solo`、`sandbox`（`services`） | Solo 会话和消息，以及沙箱状态、容量、绑定和日志 |
| `artifact`、`preview`（`services`） | 产物记录、版本与交付，以及应用预览、问题和实时会话 |
| `workspacechanges` | Solo 和工作流运行的工作区快照。为「更改」面板提供分支、增删行和逐文件差异 |
| `tokenledger` | 只追加的 Token 用量账本，供统计页、看板和顶栏读取 |
| `agentcatalog`、`workspace`、`project`、`audit`、`notification`（`services`） | Agent 定义、工作区与设置、项目、审计事件和通知状态 |

`auth`、`gateshare` 和 `embed` 实现领域规则并管理数据表。`LiveSession` 表归 `preview`，现有写入还在 `engine/live.go`，由 #1472 迁出。

### 平台层 {#server-foundation}

| 包 | 职责 |
| --- | --- |
| `sandboxgw` | 控制面调用网关、WSP 和 SSH 的客户端 |
| `previewexpose` | 计算应用预览暴露策略，包括直连、通配子域名反向代理和关闭 |
| `solobackup` | 已停止沙箱的工作区归档存储，支持使用 S3 兼容存储或本地目录 |
| `clicatalog`、`opencodecatalog`、`codexoauth` | 编码工具的模型目录，以及 Codex 的 ChatGPT 登录与刷新客户端 |
| `models` | 暂存共享表结构及类型定义。每张表归清单中的领域或编排模块，表结构随模块化迁入 |
| `database` | 打开 SQLite、MySQL 或 PostgreSQL，执行迁移及工作区初始化 |
| `filestore`、`blob` | 数据库之外的文件存储。`filestore` 管理按内容寻址的引用，`blob` 保存附件并提供 `blob:{id}` 引用 |
| `crypto`、`envauth` | 凭据加密设施及编码工具对应的凭据环境变量名 |
| `config` | YAML 配置与热加载，优先级为环境变量、配置文件、代码默认值 |
| `logging`、`shutdown`、`textutil`、`version` | JSON 日志、排空状态、脱敏与截断、版本号 |

`acpchunk` 作为无会话状态的 ACP 帧处理代码登记在平台层。`services/enums.go` 暂时与 `models` 同属平台模块，里面的固定值类型由 #1472 随业务代码拆分。

#### 沙箱客户端 {#server-sandbox}

| 文件 | 作用 |
| --- | --- |
| `manager.go` | `Manager` 通过 sandbox-gateway 创建和销毁沙箱，定义沙箱规格、仓库和 Git 凭据 |
| `gateway.go`、`gateway_connections.go` | 网关客户端和命名连接。已有沙箱的 ID 记录所属连接，修改默认网关不会改变它们的绑定 |
| `gateway_bridge.go` | `gateway` 传输模式下的本地监听器，让现有的 HTTP、WebSocket 和 SSH 调用经网关的 v2 通道到达沙箱 |
| `acp/` | WSP/1 会话客户端：发起回合、在回合中插入引导消息、重启后重新接上进行中的回合，识别连接中断和 Agent 长时间无响应 |
| `ssh.go`、`runtime_ensure.go` | SSH 连接；检查运行中的沙箱的运行时包版本，不一致时推送并按需重启服务 |
| `confighome/`、`inject_bundle.go` | 为所选 CLI 生成配置目录（MCP、规则、技能等），打成短时可下载的配置包供沙箱启动时注入 |
| `workspace_archive.go` | 以 gzip tar 流式归档和恢复工作区，排除可重建的依赖和缓存目录 |
| `idle_activity.go`、`memory_trim.go` | 判断沙箱内是否仍有模型回合在执行，用于空闲回收；E2B 空闲内存归还 |
| `reprime.go` | 在运行中的共享沙箱上按新规格重新初始化环境 |

### 组合根和命令 {#server-commands}

| 命令 | 作用 |
| --- | --- |
| `cmd/server` | 装配 HTTP、模块实现与客户端，启动主服务 |
| `cmd/doctor` | 健康检查，发布栈的容器健康检查调用它 |
| `cmd/gen-configdoc` | 从配置定义生成 `CONFIGURATION.md`，CI 检查是否同步 |
| `cmd/gen-errcodes` | 从服务端的错误码定义生成前端类型 |
| `cmd/gen-nodereg` | 从 `nodereg` 生成前端节点清单 |
| `cmd/gen-codingtools` | 从 `codingtools/` 生成编码工具的服务端、前端和沙箱数据 |
| `cmd/gen-plugins` | 从仓库根的构建清单生成服务端与前端的功能插件注册表 |
| `cmd/acpsmoke` | 手动测试沙箱 ACP 客户端 |

## 新行为放哪里 {#where-new-behavior-goes}

| 想做的事 | 放在哪里 |
| --- | --- |
| 加一张表或一个字段 | 在负责该表的模块修改，归属见 `tables`。#1488 落地后还要更新模式快照，由维护者加 `schema-change` 标签。 |
| 加一个 HTTP 接口 | 所属模块的 handler。#1473 落地后同时更新 `server/openapi/paths/<模块>.yaml`。 |
| 加一个跨模块的原子操作 | 编排层的工作单元，按 #1474 登记到 `server/architecture.json` 的 `unitsOfWork`。 |
| 加一种编码工具 | 在 `codingtools/` 写一份描述，登记手写的 `modelrouting.Backend` 常量，加入图标和文案。传输方式不同时增设适配器，沙箱镜像按安装需求更新。同步补齐 Agent E2E 矩阵。 [Agent 后端适配器 SEAM.md](https://github.com/cocofhu/grasp/blob/main/server/internal/runtime/api/SEAM.md) |
| 加一个节点类型 | 在 `nodereg/provider` 提供规格和执行逻辑，由 `nodereg/module.go` 登记。前端清单由 `cmd/gen-nodereg` 生成。 [节点类型 SEAM.md](https://github.com/cocofhu/grasp/blob/main/server/internal/nodereg/api/SEAM.md) |
| 加一个内置工具 | 在 `mcp/module.go` 组装所属领域的工具。 [内置工具 SEAM.md](https://github.com/cocofhu/grasp/blob/main/server/internal/mcp/toolreg/api/SEAM.md) |
| 加一种 @ 引用来源 | 在 `plugins/reference/server/module.go` 和 `plugins/reference/web/source/index.ts` 登记。 [引用来源 SEAM.md](https://github.com/cocofhu/grasp/blob/main/server/internal/reference/api/SEAM.md) |
| 加一个功能级插件 | 在 `plugins/` 下建立功能目录和 `plugin.yaml`，更新 `plugins.yaml` 并生成注册代码。 [功能级插件开发](https://github.com/cocofhu/grasp/blob/main/docs/dev/feature-plugins.md) |
| 加一种文件存储 | 产物和其他负载的提供者按文件存储扩展点接入。附件由 `blob.Store` 保存。 [文件存储 SEAM.md](https://github.com/cocofhu/grasp/blob/main/server/internal/filestore/api/SEAM.md) |
| 加一种沙箱云厂商 | 见[扩展点约定](#seams)。按现有网关契约实现适配网关，或在独立的网关 Go 模块实现 `driver.Driver`。 |
| 加一种预览暴露方式 | 从 `previewexpose/module.go` 登记提供者。 [预览暴露 SEAM.md](https://github.com/cocofhu/grasp/blob/main/server/internal/previewexpose/api/SEAM.md) |
| 加一种代码托管实现 | 在 `codehosting/module.go` 登记托管商、凭据键和交付指引。 [代码托管 SEAM.md](https://github.com/cocofhu/grasp/blob/main/server/internal/codehosting/api/SEAM.md) |
| 加一个对话命令 | `chatcmd`。 |
| 加一个错误码 | 在 `apperr/codes.go` 声明，经 `cmd/gen-errcodes` 生成类型，再补齐 `errors.json` 的文案。 |
| 定义一组固定取值 | 声明带 `//grasp:enum` 的具名类型，见根目录 `AGENTS.md` 第 8 条。 |
| 加会话工具栏按钮、会话面板或产物预览 | 在前端对应的登记表添加一个条目，并为组件补上挂载和卸载测试。 |

### 会话和产物界面的登记表

工具栏登记表位于 `web/src/lib/chat/conversationToolbarRegistry.ts`。条目声明标识、顺序、图标、标题、适用场景和显示条件。工作区改动入口保留在各自的页头或输入区，沙箱信息沿用 Solo 页头。新增入口时，由该功能提供组件和显示条件。

面板登记表位于 `web/src/lib/chat/conversationPanelRegistry.ts`。条目声明模式、顺序、标题、图标和未读来源。会话外壳负责键盘操作、焦点和面板宽度。切换资源与产物时，面板继续使用当前工作区实例。

产物预览登记表位于 `web/src/lib/run/artifactPreviewRegistry.ts`。条目声明匹配条件和优先顺序。预览外壳保留加载、重试、放大和导出操作。组件卸载时清理自己创建的监听、计时和请求。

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
