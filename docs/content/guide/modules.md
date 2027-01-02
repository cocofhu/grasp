---
title: Grasp 模块架构
navTitle: 模块架构
description: 按代码模块拆解 Web 前端、服务端各层、sandbox-gateway 和沙箱内 backend 的职责与依赖方向。
section: start
order: 45
keywords: [模块, modules, 包, package, plugins, plugin.go, conversationops, runtime, sandbox, gateway, driver, backend, ACP, Vue]
---

本页按代码模块介绍 Grasp。整体连接方向见[系统架构](/guide/architecture/)。根目录的 `architecture.json` 定义全局分层，插件目录下的同名文件声明模块、依赖和路由归属。

## 依赖规则 {#rules}

- 服务端按平台、领域、编排、入口、组合根逐层向上组织。依赖向下，同层依赖也在所属插件 `architecture.json` 的 `deps` 中声明。领域模块管理自己的表和业务规则，编排模块负责跨模块用例，入口负责请求解析、鉴权与协议转换。`testkit` 仅供测试使用。
- 对话状态以服务端为准。前端只按 `turnqueue` 推送的状态绘制，断线重连后从服务端重建，不在页面上猜测回合结果。
- 沙箱 backend 也按层分开：`handler` 不持有队列，`service` 不关心具体 CLI 协议，新增 Agent 传输方式只改 `provider` 一层。

子包继承最近的模块目录 `dir` 的归属。`packages` 中的例外只对指定包生效。`internal/archguard` 从插件的 Schema 注册信息确定表归属，再核对模型定义、依赖和事务边界。

| # | 检查 | 约束 |
| --- | --- | --- |
| 1 | 归属完整 | 每个非测试 Go 文件和 `serverschema.Tables()` 注册的每张表只归到一个模块，清单路径和表必须存在。 |
| 2 | 层级方向 | 按被引用对象的声明文件判定跨模块依赖，低层不得依赖高层，生产代码不得引用 `testkit`。 |
| 3 | 声明依赖与无环 | 对平台层以上的模块依赖必须登记，登记的依赖必须在生产代码中实际使用。领域模块之间、编排模块之间都不能形成依赖环。 |
| 4 | 表归属 | 只有所有者可以直接使用表类型或在 GORM `Table(...)` 调用中使用表名。 |
| 5 | 事务边界（#1474） | 跨模块事务由编排层的工作单元负责，登记在 `unitsOfWork`，通过同一个事务调用各模块的 API。 |
| 6 | 包大小 | 一个 Go 包最多 6,000 行非测试代码。 |
| 7 | 契约宽度（#1469） | 模块 `api` 包最多导出 40 个标识符。 |
| 8 | 扩展点（#1491） | 提供者只依赖本扩展点的定义和平台层。只有组合根和所属模块可以导入提供者，登记只放在组合根或所属模块的 `module.go`。 |
| 9 | 只通过 `api` 调用（#1653） | 组合根和测试支撑以外的模块，引用领域模块时只能使用对方的 `api` 包。 |
| 10 | 原始连接（#1653） | `plugins/storage/database` 以外不得新增 `database.Handle.Connection()` 调用，加入调用方事务时使用 `Handle.For(ctx)`。 |

事务检查从 GORM 闭包的表类型参数、表结构字面量、`Table` 的表名，以及传给其他模块的事务对象或 `database.WithTx` 上下文确定参与模块。模块内部存储通过 `database.Handle` 获取调用方事务。检查有两个盲区：它不会展开同模块辅助函数，也不会解析 `Exec` 或 `Raw` 中的 SQL 表名。读取调用方传入的结构体字段不会增加参与模块。

表归属检查识别 Go 类型及 GORM `Table(...)` 的常量表名。原生 SQL `Exec`、`Raw` 中的表名需要在审阅时核对。

`serverschema.Tables` 汇集各模块注册的表，架构检查会核对每张表的声明包和所属模块。所有领域包以及队列、模型选择、引用查找和 `handoff` 包都通过接口使用沙箱能力。直接或间接导入网关客户端都会触发检查。

### HTTP 契约 {#http-contract}

新增路由时同步填写 OpenAPI 和模块清单中的前缀。契约测试比对请求方法与路径，按最长前缀确定归属。没有匹配任何接口的前缀会触发检查。WebSocket 帧和 SSE 事件由 JSON 快照固定。

### 能力扩展点 {#seams}

模块可用扩展点组织同一能力的多个实现。**定义**声明接口、DTO 和错误码，能力方法的第一个参数为 `context.Context`，并使用与模块 `api` 一致的传输无关类型。**提供者**各有自己的实现包，只依赖本扩展点的定义和平台层。**使用方**只依赖定义，通过接口调用能力。

定义包提供按具名字符串类型登记的 `Registry`。在组合根或所属模块的 `module.go` 普通函数中显式调用 `Registry.Register`，由编译链接确定可用实现。archguard 会报告 `init()` 中的登记。使用原有配置项和默认值选择提供者，无选择配置的能力继续显式装配。守卫按定义包的 Go 类型识别源码中对 `Registry.Register` 的直接使用，并报告 `init()` 与包级初始化中的使用。

在 `architecture.json` 的 `seams` 对象中，以扩展点名称为键登记 `definition`、`providers` 和原有配置项 `config`。包目录相对于仓库根目录，所属模块由 `definition` 的归属确定。到定义包读取 `SEAM.md`，其中列有提供者、调用方、配置、契约测试和新增实现的步骤。

每个提供者都调用 `<扩展点>test.RunContractTests(t, newProvider)`，另设测试核对所有已登记名称均有对应的契约测试。尚未迁移的能力可从下表给出的现有入口查找，定义包就位后按其 `SEAM.md` 操作。参见 [SEAM.md 模板](https://github.com/cocofhu/grasp/blob/main/docs/dev/seam-template.md)及 [formatter 最小示例](https://github.com/cocofhu/grasp/blob/main/internal/archguard/testdata/seam/internal/formatter/api/SEAM.md)。

## Web 前端 {#web}

主应用在 `web/`，使用 Vue 3、Vue Router、Pinia、vue-i18n 和 ECharts。插件的组件和测试在 `plugins/<name>/web/`。`plugins/tsconfig.json` 继承 Web 工程配置，复用 `web/node_modules` 里的依赖。

| 目录 | 职责 |
| --- | --- |
| `src/data/` | 侧栏和设置导航、MCP 预设等静态数据 |
| `src/router/` | 注册页面路由。预览抽屉使用与登录会话绑定的短期票据 |
| `src/locales/` | `zh-CN` 与 `en` 文案 |

## 服务端 {#server}

服务端使用 Gin 处理 HTTP 请求，通过 GORM 访问数据库。[完整产品清单](https://github.com/cocofhu/grasp/blob/main/profiles/full.yaml) 选择了 19 个编译期插件。每个插件目录下都有开发说明 `README.md`、构建清单 `plugin.yaml`、模块归属表 `architecture.json` 和入口 `plugin.go`。

`cmd/gen-plugins` 从产品清单读取插件和部件，检查各插件 `Inputs` 与 `Outputs` 的类型，生成按依赖顺序调用 `Register` 的 Go 代码。`cmd/grasp` 执行这些调用。例如 Preview 负责 MCP 预览登记、页面地址和用户反馈，HTTP 代理使用同一份登记。插件内的服务由插件自行构造。

### 入口与接入层 {#server-entry}

以下表格中的路径均相对于 `plugins/`。一个插件可以包含多个模块，模块的层级以各自的 `architecture.json` 为准。

| 目录 | 职责 |
| --- | --- |
| `http/router`、`http/handlers` | 注册 API、WebSocket、沙箱代理和预览路由，校验预览请求并重写响应 |
| `web` | 挂载 Web 应用和静态资源，设置允许嵌入的来源 |
| `page-harness` | 通过 HTTP 扩展点提供页面选取、标注和聊天窗口。移除插件仍可使用基础预览 |
| `ssh-gateway/ssh` | 本地 IDE 的 SSH 入口，按 `sbx-<id>` 用户名选择沙箱，用登记的公钥认证 |
| `desktop-browser/browser` | 用同一桌面启动绑定经本池 Gateway 打开 Browser（CDP）和 Desktop（画面、声音）流。重新连接沿用浏览器中已有的普通页面 |

### 编排与会话层 {#server-orchestration}

| 目录 | 职责 |
| --- | --- |
| `agent-loop/execution/session` | 创建和恢复会话，管理聊天进程，校验侧聊权限并将消息排入目标会话队列 |
| `agent-loop/execution/selection` | 校验下一轮的模型、推理强度和服务档位 |
| `agent-loop/execution/references` | 固定本轮已授权的引用 |
| `agent-loop/chatcmd`、`agent-loop/history` | 处理对话命令与跨会话历史查询 |
| `conversation/queue` | 维护待执行回合、单一执行者、取消和回执，支持客户端重连后重建状态 |
| `redis` | 提供可选的跨节点通知。队列从数据库读取最新进度 |
| `sandbox/manager`、`sandbox/runtime` | 分配和回收项目沙箱，管理恢复点，生成启动配置、提示词及凭据绑定 |
| `mcp/host` | 为会话签发工具端点和令牌，核对工具授权，调用所选插件提供的工具 |
| `reference` | 按产品选择会话、GitHub 和产物来源，在授权范围内解析并固定 @ 引用 |
| `conversation/platformstatus`、`agent/onboarding` | 查询平台状态，完成首次安装与默认助手配置 |

### 领域层 {#server-domain}

| 目录 | 职责 |
| --- | --- |
| `identity` | 管理账户、认证、安装设置、审计和预览抽屉票据 |
| `usage` | 管理 Token 用量账本、S3 报告和启动重放，提供统计、明细和模型计价。用量类型在 `usage/api/tokens` |
| `agent` | 管理 Agent 目录、模型路由、凭据和工具授权。`agent/api/tool` 定义工具声明与调用类型 |
| `projects` | 管理 Git 仓库设置、项目与多仓库工作区。`projects/workspaces/api/worktree` 定义签出、校验、合并、移除及快照接口 |
| `conversation/records` | 保存会话和消息。`api/message`、`api/sessionstate`、`api/chatref` 和 `api/attachments` 分别定义消息、会话状态、引用和附件契约 |
| `sandbox/records` | 管理沙箱状态、容量、绑定和日志 |
| `workspace-changes` | 保存 Git 基线和快照，比较工作区文件改动，同一工作区的会话共享结果 |
| `artifact`、`preview` | 分别管理产物版本与交付、应用预览登记、地址策略与问题记录 |

### 平台层 {#server-foundation}

| 目录 | 职责 |
| --- | --- |
| `code-hosting` | 管理 GitHub、GitLab 仓库与凭据匹配规则，提供 Git 引用类型和 GitHub 查询客户端 |
| `storage/database` | 打开 PostgreSQL 或 MySQL，按已选插件模型迁移表结构并初始化数据 |
| `storage/filestore`、`storage/blob`、`storage/objectstore` | 管理按内容寻址的文件、附件和归档对象。`blob:{id}` 仅用于定位文件，读取仍需鉴权 |
| `agent/catalog/api/clicatalog`、`agent/opencodecatalog` | 提供编码工具和模型目录 |
| `agent/credentials/api` | 提供凭据加密、工具环境变量映射和 Codex 登录客户端 |

仓库根目录的 `kernel/` 提供注册、生命周期、作用域、配置读取工具、通用错误和国际化机制。`cmd/grasp/` 负责部署配置、日志和表注册汇总。根目录 `internal/` 只用于构建、检查和测试。插件维护业务类型、配置、自有错误和翻译。插件内部的 `internal/` 限制实现包的导入范围。

#### 沙箱客户端 {#server-sandbox}

Gateway 客户端位于 `plugins/sandbox/gateway`，以下路径相对于该目录。ACP 数据帧由 `plugins/agent-loop/internal/acpchunk` 处理。

| 文件 | 作用 |
| --- | --- |
| `manager.go`、`project_inputs.go`、`repository_env.go` | 通过 Gateway 分配项目资源，准备启动包和仓库参数 |
| `gateway.go`、`gateway_connections.go`、`inventory.go` | 解析资源池并区分各池的清单是否完整。修改默认池后，已有沙箱保持原绑定 |
| `gateway_bridge.go` | 只为 Session 保留回环监听。启动绑定失效时关闭关联的连接 |
| `desktop.go` | 按已授权沙箱的资源池、实例和本次启动打开固定服务。CDP 发现和 WebSocket 各用一条 Browser 流，发现结果只提供浏览器路径 |
| `acp/` | WSP/1 会话客户端：发起回合、在回合中插入引导消息、重启后重新接上进行中的回合，识别连接中断和 Agent 长时间无响应 |
| `ssh.go`、`runtime_bundle.go` | 建立 SSH 连接，为新建或冷重建的沙箱加载运行时包 |
| `confighome/`、`inject_bundle.go` | 为所选 CLI 生成配置目录（MCP、规则、技能等），打成短时可下载的配置包供沙箱启动时注入 |
| `workspace_archive.go` | 以 gzip tar 流式归档和恢复工作区，排除可重建的依赖和缓存目录 |
| `idle_activity.go`、`memory_trim.go` | 判断沙箱内是否仍有模型回合在执行，用于空闲回收；E2B 空闲内存归还 |
| `worktree.go`、`script_stream.go` | 管理项目工作树和脚本输入输出。Workspace Changes 插件负责创建和比较 Git 快照 |

### 组合根和命令 {#server-commands}

| 命令 | 作用 |
| --- | --- |
| `cmd/grasp` | 装配 HTTP、模块实现与客户端，启动主服务 |
| `cmd/doctor` | 健康检查，发布栈的容器健康检查调用它 |
| `cmd/gen-configdoc` | 从配置定义生成 `docs/reference/CONFIGURATION.md`，CI 检查是否同步 |
| `cmd/gen-errcodes` | 从各插件的 `errors.yaml` 生成 Go 错误码和 Web 清单 |
| `cmd/gen-codingtools` | 从 `plugins/agent/codingtools/` 生成编码工具的服务端、前端和沙箱数据 |
| `cmd/gen-plugins` | 从 `profiles/` 下的产品清单生成服务端与前端插件注册表 |
| `cmd/acpsmoke` | 手动测试沙箱 ACP 客户端 |

## 新行为放哪里 {#where-new-behavior-goes}

| 想做的事 | 放在哪里 |
| --- | --- |
| 加一张表或一个字段 | 在所属插件的模块中修改，新增的表通过清单中 `schemas` 声明的提供者注册。同步更新模式快照，由维护者加 `schema-change` 标签。 |
| 加一个 HTTP 接口 | 所属模块的 handler。同时更新 `plugins/<插件>/openapi/paths/<模块>.yaml`。 |
| 加一个跨模块的原子操作 | 编排层的工作单元，按 #1474 登记到 `architecture.json` 的 `unitsOfWork`。 |
| 加一种编码工具 | 在 `plugins/agent/codingtools/` 写一份描述，登记手写的 `clicatalog.Backend` 常量，加入图标和文案。传输方式不同时增设适配器，沙箱镜像按安装需求更新。同步补齐 Agent E2E 矩阵。 [编码工具启动入口](https://github.com/cocofhu/grasp/blob/main/plugins/sandbox/manager/launch.go) |
| 加一个内置工具 | 在所属插件的 `plugin.yaml` 声明，在 `tools/` 实现 `Bind`，登记 `mcp-tools` 提供者并重新生成装配代码。 [内置工具 SEAM.md](https://github.com/cocofhu/grasp/blob/main/plugins/mcp/api/SEAM.md) |
| 加一种 @ 引用来源 | 在 `plugins/reference/parts/` 和 `plugins/reference/web/parts/` 增加实现，在插件清单和产品清单中启用该部件。 [引用来源 SEAM.md](https://github.com/cocofhu/grasp/blob/main/plugins/reference/api/SEAM.md) |
| 加一个功能级插件 | 在 `plugins/<name>/` 添加 `README.md`、`plugin.go`、`plugin.yaml` 和 `architecture.json`，更新产品清单，运行 `go run ./cmd/gen-plugins`。 [功能级插件开发](https://github.com/cocofhu/grasp/blob/main/docs/dev/feature-plugins.md) |
| 加一种文件存储 | 产物和其他负载的提供者按文件存储扩展点接入。附件由 `blob.Store` 保存。 [文件存储 SEAM.md](https://github.com/cocofhu/grasp/blob/main/plugins/storage/filestore/api/SEAM.md) |
| 加一种沙箱云厂商 | 在 Gateway 模块实现 `driver.Driver`，与其他驱动共用 Server 和 Runtime 协议。 |
| 加一种预览暴露方式 | 从 `plugins/preview/module.go` 登记提供者。 [预览暴露 SEAM.md](https://github.com/cocofhu/grasp/blob/main/plugins/preview/internal/address/SEAM.md) |
| 加一种代码托管实现 | 在 `plugins/code-hosting/hosts/module.go` 登记托管商、凭据键和交付指引。 [代码托管 SEAM.md](https://github.com/cocofhu/grasp/blob/main/plugins/code-hosting/api/SEAM.md) |
| 加一个对话命令 | `plugins/agent-loop/chatcmd`。 |
| 加一个错误码 | 在 `plugins/<name>/errors.yaml` 声明错误码和分类，运行 `go run ./cmd/gen-errcodes`，在该插件的 `locales/{en,zh-CN}.json` 中补齐翻译。 |
| 定义一组固定取值 | 在所属插件声明带 `//grasp:enum` 的具名类型，见根目录 `AGENTS.md` 第 8 条。 |
| 加会话工具栏按钮、会话面板或产物预览 | 在前端对应的登记表添加一个条目，并为组件补上挂载和卸载测试。 |

### 会话和产物界面的登记表

页面、导航和会话面板随业务插件加载。插件设置 `web: true` 后在 `web/plugin.ts` 声明这些贡献。构建工具按产品生成入口。根目录 `web/` 承载 Vue、通用布局、路由守卫和构建依赖，`plugins/web/` 在 Go 程序中交付前端文件。

工具栏登记表位于 `plugins/conversation/web/contracts/conversationToolbarRegistry.ts`。条目声明标识、顺序、图标、标题、适用场景和显示条件。工作区改动入口保留在各自的页头或输入区，沙箱信息沿用 Conversation 页头。新增入口时，由该功能提供组件和显示条件。

面板登记表位于 `plugins/conversation/web/lib/chat/conversationPanelRegistry.ts`。条目声明模式、顺序、标题、图标和未读来源。会话外壳负责键盘操作、焦点和面板宽度。切换资源与产物时，面板继续使用当前工作区实例。

产物预览登记表位于 `plugins/artifact/web/lib/conversation/artifactPreviewRegistry.ts`。条目声明匹配条件和优先顺序。预览外壳保留加载、重试、放大和原文件下载操作。JSON 文件统一按源码展示，文件名和正文字段不会触发额外的产物请求。组件卸载时清理自己创建的监听、计时和请求。

## sandbox-gateway {#gateway}

代码在 `sandbox-gateway/gateway/`，是独立的 Go 服务，也使用 Gin 和 GORM。每个部署只加载一种驱动。

| 包 | 职责 |
| --- | --- |
| `api` | 接收 Server 发起的 HTTP 控制请求，校验池密钥后处理沙箱生命周期操作 |
| `service` | 启动时对账已有沙箱，通过所选驱动创建、停止、恢复、重装和删除沙箱 |
| `driver` | `Driver` 接口（创建、启动、停止、销毁、重装、查询等）及 `docker`、`kubernetes`、`e2b` 三种实现，另有测试用的 `fake` |
| `store`、`database`、`models` | 沙箱记录和创建规格。数据库默认 PostgreSQL，也支持 MySQL |
| `config` | 配置文件、环境变量、资源默认值与校验 |

配置项见[Gateway 参数](/help/gateway-reference/)，接口定义见 [Sandbox Gateway API](https://github.com/cocofhu/grasp/blob/main/sandbox-gateway/gateway/docs/API.md)。

## 沙箱内 backend 与运行时 {#sandbox}

`sandbox-gateway/sandbox/cmd/backend` 启动项目服务并主动连接 Server。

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
| `desktop` | 桌面镜像的模式检测、应用目录、控制权状态、启动台和桌面 MCP |
| `vncws` | 桌面镜像在 `6080` 上的 WebSocket 前端，转发 VNC 画面和声音 |

启动脚本在 `scripts/`：`grasp-bootstrap.sh` 打进镜像，负责下载和安装运行时包；`startup.sh`、`services.sh`、`vnc-preview.sh` 等进运行时包，负责注入配置、克隆仓库和启停服务。镜像和运行时包的分工见[系统架构](/guide/architecture/#runtime-bundle)。
