# acp-bridge

在浏览器里连接本机编码 Agent 的轻量网关：HTTP 静态页 + WebSocket，按各 Agent 的原生协议桥接（Cursor 走 `@cursor/sdk`，其余为 ACP、stream-json、app-server 等），便于在网页里对话，并把文件、终端等能力交给官方 Agent 处理。

## 功能概览

- **单进程网关**：Go（Gin）提供页面与 **`/ws`**，按会话（chat）桥接 Agent。
- **多会话 Tab**：页面顶栏可开多个 Tab，每个 Tab 是同一 provider 下独立的 Agent 会话（各自的队列、事件日志与模型），可并发运行。`/ws` 不带 `chat` 参数时落到 **`default`** 会话（平台调用即走这里，行为与单会话时代一致）；多个浏览器窗口打开同一 Tab 看到的是同一会话。会话列表只存于进程内存：刷新或换浏览器可恢复，关闭 Tab 才销毁，容器重启后只剩 `default`。
- **队列与取消**：用户消息按 FIFO 与一轮 `session/prompt` 对应；顶栏 **停止** 图标仅在 **有待处理队列**（含「进行中 / 等待模型」或仍有排队未消费）时显示，用于取消当前轮次。
- **权限与自动授权**：可在连接时开启自动授权；否则通过页面处理 `session/request_permission`。
- **聊天记录**：按 ACP `sessionId` 落在浏览器 **IndexedDB**（库 `acp-bridge-chat`），刷新可对齐同一会话。后端也可在 `connected` 时下发事件日志用于恢复界面。
- **主题**：浅色 / 深色可切换，键名 **`acp-bridge-theme`**（`light` / `dark`）。

更细的分层与扩展点见 **[ARCHITECTURE.md](./ARCHITECTURE.md)**。

## 启动沙箱：Provider / 密钥 / 模型（上游必读）

一张沙箱镜像预装六个对外 Agent CLI，运行期靠环境变量决定「用哪个 agent、拿哪个密钥、锁哪个模型」。Codex 例外：鉴权是 `CODEX_HOME/auth.json`，不是 API Key。
下面是拉起沙箱时上游需要设置的全部约定。**对外 WSP/1 协议不受影响**——这些都只作用于容器内部。

> 两条投喂路径等价：
> - **直接 `docker run -e KEY=VAL`**（自建/本地）；
> - **经网关 `POST /api/v1/sandboxes`** 的 `provider` / `env` / `config` 字段（见 `gateway/docs/API.md`）——
>   网关注入 `AGENT_PROVIDER`，`env` 原样透传进容器。默认用同一张 `universal-sandbox`。

### 1) 选 Agent —— `AGENT_PROVIDER`

- 选型：**`AGENT_PROVIDER`**，未设置时默认 `cursor`。
- 发布镜像预装七个对外 CLI（`cursor` / `claude_code` / `codebuddy` / `trae` / `opencode` / `codex` / `deepseek_harness`）。设成镜像里没有的 provider（或本地薄镜像没装的那个）会因找不到可执行文件而失败。
- 经网关时只传 `provider`，网关注入 `AGENT_PROVIDER`（默认用同一张 `universal-sandbox`）。
- 全部取值见文末「默认 transport」表（`cursor` / `claude_code` / `codebuddy` / `gemini` / `codex` /
  `opencode` / `deveco` / `copilot` / `pi` / `openclaw` / `antigravity` / `kimi` / `hermes` / `kiro` /
  `qoder` / `grok` / `trae`）。

### 2) 配密钥 —— 环境变量（首选）或注入登录态

**方式 A · 环境变量密钥（最简单）**：backend 在拉起 CLI 子进程前，会把下表的别名**归一化**成该 CLI 的原生变量。
因此**原生名或任一别名都可**，只需按所选 provider 传一个：

| provider | 归一化后的原生变量 | 也接受的别名 |
| --- | --- | --- |
| `cursor` | `CURSOR_API_KEY` | `ACP_CURSOR_API_KEY` |
| `claude_code` | `ANTHROPIC_API_KEY` | `ACP_CLAUDE_API_KEY` |
| `codebuddy` | `CODEBUDDY_API_KEY` | `ACP_CODEBUDDY_API_KEY` |
| `gemini` | `GEMINI_API_KEY` | `ACP_GEMINI_API_KEY` / `GOOGLE_API_KEY` |
| `codex` | `CODEX_HOME/auth.json`（默认 `/root/.codex/auth.json`） | 不接受 API Key；`OPENAI_API_KEY` / `ACP_CODEX_API_KEY` / `CODEX_API_KEY` 会被丢弃 |
| `opencode` | `OPENCODE_API_KEY` | `ACP_OPENCODE_API_KEY` |
| `deepseek_harness` | `DEEPSEEK_API_KEY` | `GRASP_DEEPSEEK_API_KEY` / `ACP_DEEPSEEK_API_KEY` |
| `deveco` | `DEVECO_API_KEY` | `ACP_DEVECO_API_KEY` |
| `copilot` | `GITHUB_TOKEN` | `ACP_COPILOT_API_KEY` / `COPILOT_API_KEY` |
| `pi` | `ANTHROPIC_API_KEY` | `ACP_PI_API_KEY` / `PI_API_KEY` |
| `antigravity` | `GEMINI_API_KEY` | `ANTIGRAVITY_API_KEY` / `GOOGLE_API_KEY` |
| `openclaw` | `OPENCLAW_API_KEY` | `ACP_OPENCLAW_API_KEY` |
| `kimi` | `MOONSHOT_API_KEY` | `ACP_KIMI_API_KEY` |
| `hermes` | `HERMES_API_KEY` | `ACP_HERMES_API_KEY` |
| `kiro` | `KIRO_API_KEY` | `ACP_KIRO_API_KEY` |
| `qoder` | `QODER_PERSONAL_ACCESS_TOKEN` | `ACP_QODER_API_KEY` |
| `grok` | `XAI_API_KEY` | `ACP_GROK_API_KEY` |
| `trae` | `TRAECLI_PERSONAL_ACCESS_TOKEN` | `ACP_TRAE_API_KEY` / `TRAE_API_KEY`（另 `ACP_TRAE_REGION`→`TRAECLI_HOST`） |

**方式 B · 注入 CLI 原生登录态/配置**：面向靠 OAuth 登录（而非纯 API key）的 CLI，或需要下发完整配置树时。
把该 CLI 的登录文件/配置（如 `~/.cursor` 下的登录 json、`config.toml` 等）经下节的启动包
放进 `CONFIG_ROOT` 即可。方式 A、B 可叠加。

### 3) 选模型 —— `ACP_BRIDGE_MODEL`

- **不设**：默认 `auto`，前端顶栏可按 Tab 切换（切换即重启该 Tab 的 agent）。
- **设置**：作为各 Tab 的**默认模型**；Tab 仍可另选，选「默认」即回到它。等价的启动参数是 `-model`（优先级高于环境变量）。

```bash
-e ACP_BRIDGE_MODEL=claude-4.6-opus-max      # 环境变量（推荐，经网关 env 透传）
# 或 backend -model claude-4.6-opus-max       # 启动参数
```

可用模型：`cursor` 读 `@cursor/sdk` 的 `Cursor.models.list`（基础模型 id，思考强度与 fast 是独立参数，按账号提供的组合解析）；多数 provider 无静态目录，返回空即表示交给 CLI 自行决定（auto）。

### 4) 配置根与注入 —— `CONFIG_ROOT` 与启动包

- **`CONFIG_ROOT`**：agent 配置根，按 provider 自动取（`cursor`→`/root/.cursor`、`claude*`→`/root/.claude`、
  `codebuddy`→`/root/.codebuddy`、`opencode`→`/root/.config/opencode`、`deepseek_harness`→`/root/.dsh`、其余→`/root/.<provider>`），可用 `CONFIG_ROOT` 覆盖。
  它同时是 `mcp.json` / `rules/` / `skills/` 以及上面「方式 B」登录文件的落点。
- 首次和冷恢复时，镜像入口从本池 Gateway 获取固定清单，校验 Git、可选配置和运行包后才切换。任一文件缺失或损坏都会阻止启动。
- **`/root/.sandbox/init.d/*.sh`**：按文件名排序、在服务启动前依次 `source` 的钩子（更灵活的注入方式）。

### 5) 端到端示例

在 Grasp 中配置助手和对应的模型连接。将助手加入项目会话后，Gateway 创建环境，Runner 连接本池 Gateway 并按会话启动助手。

> **token 用量**：会话若上报用量，`prompt_done` 会按模型报告本轮增量，`connected` 报告当前连接的累计量；不上报的 provider
> 直接省略该字段（帧结构不变，`capabilities.session.tokenUsage=false`）。无需上游额外配置。

## 前置条件（本地开发）

- **Go** 1.22+
- 已安装并可执行**目标 provider 的 CLI**（`cursor` 为 `/opt/grasp/cursor-sdk` 下的 `@cursor/sdk`，可用 `GRASP_CURSOR_SDK_DIR` 指向别处，另需 Node），且已按上面「配密钥」完成登录 / API 配置
- 在项目仓库根目录构建与运行（依赖 `web/` 前端资源）

## 快速开始

在仓库根目录执行 `./start.sh dev`，新建项目后从沙箱控制台打开 Agent。独立的 Runtime 集成测试可使用 `sandbox-gateway/scripts/test-runtime-e2e.sh` 及其测试服务。

### Agent、刷新与聊天记录

- **Agent 子进程**在运行 `acp-bridge` 的那台机器上、随进程常驻**；关掉终端或结束 `acp-bridge` 才会结束 Agent。**只刷新浏览器**不会停 Agent；只要服务仍在且仍是同一个 ACP `sessionId`，会重新连上同一会话。
- **聊天记录**缓存在浏览器 **IndexedDB**（库 **`acp-bridge-chat`**，键为 `sessionId`）。刷新后若 `sessionId` 一致会自动还原；IndexedDB 不可用时展示固定文案横幅，并依赖后端 eventLog 降级。**「重启」** 会拿到新的 `sessionId`：界面清空，并删除上一会话对应的本地快照；后端事件日志与用户时间线也会在重建 Agent 时清空。
- 离开页面前会尽量 **立即落盘**（`pagehide` / `visibilitychange`），减少「刚发完就刷新导致没写上」的情况。

### 界面与操作（简要）

- 顶栏显示连接状态（如 **已连接**）、**重启**（新会话）、**停止**（方形图标，仅在模型处理中或队列未清空时显示）、主题切换等。
- **显示/隐藏详情**：控制工具调用、思考过程等辅助信息的展示（偏好可记在 **`acp-bridge-hide-detail`**）。

## 命令行参数

| 参数          | 默认值            | 说明 |
|---------------|-------------------|------|
| `-gin-mode`   | `debug`           | `debug` / `release` / `test`。 |
| `-web`        | `web`             | 静态资源根目录，须含 `index.html` 与 `static/`（相对当前工作目录或绝对路径）。 |
| `-model`      | *(空，即 auto)*   | 默认 Agent 模型。也可通过环境变量 `ACP_BRIDGE_MODEL` 设置（优先级低于本参数）。各 Tab 可另选。 |
| `-password`   | *(空)*            | 登录口令，也可通过环境变量 `ACP_BRIDGE_PASSWORD` 设置。设置后须先 `POST /api/login`，凭 `agentchat_session` cookie 访问 `/ws` 与 `/api/*`。Grasp 创建的沙箱总会设置。 |

独立控制台使用 `SANDBOX_MAX_CHATS`（默认 `8`，含 `default`）限制同时存在的 Tab 数，超出时 `POST /api/chats` 返回 409。

项目模式（`GRASP_PROJECT_RUNTIME=1`）按 Chat 独立管理 Worker，不设数量上限。发送前复用同一配置的 Worker，已经退出的 Worker 则按原 Chat ID 和独立目录重新启动。每个 Worker 默认每 30 秒检查一次，确认连续空闲达到 `SANDBOX_CHAT_IDLE_TIMEOUT`（默认 `10m`）后退出。新一轮绑定或消息会重置计时。保持控制连接或查看记录不会持续续期。需要调整时，可以在 Grasp 服务端设置 `GRASP_SANDBOX_ENV=SANDBOX_CHAT_IDLE_TIMEOUT=15m`。已有环境变量时用逗号追加。

有进行中或排队的请求、待审批操作、待确认的结果或关联后台作业时暂停回收。已有原生历史的会话必须支持恢复，且磁盘上的会话标识与当前 Agent 和工作目录匹配。无法确认状态时保留进程，包括无法读取 Linux 进程树或发现未知的常驻子进程。

## 模型选择

每个 Tab（会话）可在顶栏模型按钮里单独选模型，切换只重启该 Tab 的 Agent。未选择（或选「默认」）时用默认模型：`-model` → `ACP_BRIDGE_MODEL` → 都没有则 `auto`（不传模型，由 CLI 自行决定）。默认会话 `default` 不选模型时行为与之前一致。
配置方式与环境变量见上面 **[启动沙箱 · 选模型](#3-选模型--acp_bridge_model)**。

## HTTP 路由（摘要）

| 路径 | 说明 |
|------|------|
| `/` | 主页面（`index.html`） |
| `/assets/*` | 前端静态资源（JS/CSS 等） |
| `/ws?chat=<id>` | WebSocket，JSON 消息体（见下节）；`chat` 缺省为 `default` |
| `GET /api/chats` | 会话列表 `{chats:[{id,title,model,busy,connected,createdAt}], max, defaultModel}` |
| `POST /api/chats` | 新建会话 `{title?, model?}`（`model` 空 = 跟随默认），Agent 在首次 connect 时启动；超上限 409 |
| `PATCH /api/chats/:id` | 重命名 `{title}` |
| `DELETE /api/chats/:id` | 结束该会话 Agent 并移除；`default` 不可删 |
| `/api/prompt_queue?chat=` | 只读队列快照 JSON（对齐调试 / 外部观测） |
| `/api/events?chat=` · `/api/models?chat=` · `POST /api/model?chat=` | 同原语义，作用于指定会话（缺省 `default`）；`POST /api/model` 传空串恢复跟随默认 |

新会话的 `connect` 若未带 cwd / MCP，会沿用 `default` 会话的工作目录与 MCP 列表；各会话共享同一工作区，并发改同一文件可能冲突。

其它未知 **GET** 会回退到 `index.html`（便于前端路由）；**/api/** 下未匹配路径返回 404。

## WebSocket 消息（摘要）

前端与后端通过 **`/ws`** 交换 JSON，常见 `op`：

- **`connect`**：同步工作目录、fsRoot、MCP、自动授权等；若尚无 Agent 则拉起 / 握手。
- **`chat`**：用户文本入队；忙时 FIFO，与一轮 `session/prompt` 对应。
- **`cancel`**：停止当前轮次（对应顶栏停止图标）。
- **`restart_agent`**：结束子进程并重新握手 / `session/new`。`preserveHistory: true` 保留聊天记录和队列。
- **`chat_command`**：把平台提供的斜杠命令入队。控制台的 `chat` 帧使用 `text` 字段时同样识别这些命令。
- **`permission`**：用户对权限请求的选择（非自动授权时）。

具体字段以 `internal/handler/websocket.go` 与前端 `web/static/js/ws/session.js` 为准。

### WebSocket 与访问控制

会话页面和 WebSocket 使用 Grasp 的同一入口及路径前缀。反向代理应保留 Host 和 WebSocket Upgrade 头。用户通过 Grasp 登录并接受项目权限检查。平台向 Runtime 转发请求时使用内部凭据。

## 常见问题

| 现象 | 可能原因与处理 |
|------|----------------|
| 会话连接超时 | 检查 Runtime 注册状态以及入口是否支持 WebSocket 升级。 |
| **1006** 异常断开 | 多为代理不支持 **Upgrade**、网络中断或中间设备断开长连接。 |
| Agent 立刻退出 / 聊天报错 | 确认本机能运行所选 Agent（`cursor` 需 `@cursor/sdk` 已安装并设置 `CURSOR_API_KEY`），且已完成 **login** 或 API 密钥配置，并在运行 `acp-bridge` 的终端查看日志。 |
| 修改前端不生效 | 浏览器强刷或清缓存；确认 `-web` 指向你正在编辑的 `web` 目录。 |

## 日志串联（排查问题）

服务端日志使用统一前缀 **`acp-bridge`**。跨模块排查可在同一段日志里搜：

| 键 | 含义 |
|----|------|
| **`cid=`** | 一条 WebSocket 连接（连接到断开） |
| **`oid=`** | 一次用户 `chat` → 入队 → `session/prompt` 执行 |
| **`sid=`** | ACP `sessionId`；stdio 侧在 `session/new` 前可能为 `handshake` |
| **`pid=`** | Agent 子进程，stderr 行前缀 `agent pid=…` |

示例：先看到 `ws cid=… oid=…: chat 已入队`，再用同一 **`oid=`** 搜 `prompt … oid=` 与 `acp … Call`，即可对齐浏览器入站到 Agent RPC。

## 目录结构（简）

```
cmd/backend/          # 入口
internal/
  acp/                # JSON-RPC over stdio、Panel、fs/terminal/权限
  provider/           # 与具体 CLI 协议解耦的 Session/Provider 抽象（不引入任何 CLI）
    acpx/             # 长驻 transport：把 acp.Panel 适配为 provider.Session
    oneshot/          # one-shot transport 引擎：每轮起进程 + resume + 统一事件 mapper
    streamjson/       # codec：Gemini 用 -p 传文本，Claude Code 和 CodeBuddy 用 stdin 传 NDJSON 文本及后续输入，附件均引用已落盘路径
    opencodejson/     # codec：run --format json 事件流（type + 嵌套 part，含 token 用量）
    copilot/          # codec：dotted 事件（assistant.message* / tool.execution_complete + 合成 result）
    openclaw/         # codec：单个整块 JSON 结果文档（payloads + meta.agentMeta），NDJSON 兜底
    codex/            # 长驻 transport：codex app-server（JSON-RPC thread/turn，turn/steer 引导、turn/interrupt 软中断）
    opencode/         # 长驻 transport：opencode serve（HTTP + 事件流，prompt_async 引导、abort 软中断）
    pi/               # 长驻 transport：pi --mode rpc（stdio JSON 行，steer 引导、abort 软中断；会话即 --session 文件）
  agents/             # provider 注册表：AGENT_PROVIDER 选型 + FromEnv/Current/ConfigRoot（唯一选型入口）
  envutil/            # KEY=VALUE 环境变量切片读写，供凭据别名归一化
  service/            # Bridge：Agent 生命周期、WS 广播、排队与 prompt（依赖 provider.Session）
  handler/            # HTTP / WebSocket
  router/             # Gin 路由与优雅退出
  correl/             # 短 ID 生成（日志串联）
web/                  # 前端（ESM + 静态资源）
```

## Agent Provider 抽象（多 transport，不改对外协议）

网关不再绑定单一 CLI 协议。`internal/provider` 定义了与传输无关的 `Session` / `Provider`
抽象，`Bridge` 只依赖 `provider.Session`；`internal/agents` 是唯一的选型入口。据此，一套代码可
驱动多类 Agent CLI，而 **对外 WSP/1 协议（`/ws`、`/api/capabilities`、`/api/events`）帧与语义完全不变**。

- **transport 两类**：
  - **长驻（long-lived）**：一个常驻子进程 + JSON-RPC over stdio，多轮走 `session/prompt`。
  - **one-shot**：每轮拉起一个新进程，跨轮靠 `--resume <sessionId>` 续接；引擎内置 resume
    失败回退（一次性以全新会话重试）、stderr 环形缓冲（便于定位原生崩溃），并把各 CLI 的流式
    输出归一化为统一事件（text / thinking / tool_use / tool_result / error），再映射为既有的
    `session/update` 帧。
- **codec**：one-shot 下各 CLI 的差异只体现在「如何拼 argv」「如何解析输出」两点，分别由
  `streamjson` / `opencodejson` / `copilot` / `openclaw`
  等 codec 承担；新增一个同类 CLI 通常只是加一条注册项。
- **引擎解析模式**（codec 可选实现，用以覆盖非「逐行 NDJSON」的 CLI）：
  - `StatefulCodec`：每轮返回一个全新的行解析器，用于需要跨行状态的 CLI（活跃模型、增量去重、
    文本清洗缓冲），避免单例 codec 在并发会话/多轮间串状态（`copilot`）。
  - `WholeOutputCodec`：CLI 输出的是单个（通常美化过的）整块 JSON 文档而非 NDJSON 时，引擎一次性
    读满 stdout 再整体解析（`openclaw`）。
  - `LogFileCodec`：CLI 把机读旁路（会话 id、结构化错误）写入 `--log-file` 而非 stdout 时，引擎分配
    临时日志文件、注入 argv，进程退出后回收解析。
  - `SessionInitializer`：会话句柄需在首轮前显式分配（如会话文件路径）而非从输出中发现时，引擎在
    Open 时分配并作为每轮 resume 指针（`openclaw`）。
  - 附件（图片 / 文件）统一策略：Bridge / oneshot 将 base64 落到 `/tmp/sbx-attach/<blob id>/<文件名>`
    （无 `ref` 时用内容哈希作目录），把绝对路径写入用户正文后的 `<attached_files>` 块，由 Agent 用 Read 打开；
    不再依赖各 CLI 原生 image block。附件在沙箱生命周期内保留，后续追问与切换模型可按原路径读取；
    带 `history: true` 的附件是平台为接续上下文重新下发的历史附件，单独列出，不计入本轮用户附件。
- **默认 transport 按 CLI 的主用无头契约选择**（在 `internal/agents/registry.go` 单点维护）：

  | provider | 默认 transport | 启动 / 续接要点 |
  | --- | --- | --- |
  | `cursor` | 长驻 SDK（Node 桥接） | `node bridge.mjs` 驱动 `@cursor/sdk` 的本地 Agent：只加载 project 与 user 设置（不加载插件、团队与 MDM 配置，`~/.cursor/mcp.json` 仍生效），平台 MCP 随会话下发；`Agent.resume(agentId)` 接回，`run.steer` 引导，`run.cancel` 中断；模型为基础 id 加思考强度 / fast 参数，没指定的参数取 Cursor 的默认组合（fast 除外，默认关） |
  | `claude_code` / `codebuddy` | stream-json（one-shot） | `-p --output-format stream-json --input-format stream-json --replay-user-messages`，prompt 走 stdin stream-json 信封，本轮 stdin 保持打开以接收引导；`--resume` |
  | `gemini` | stream-json（one-shot） | `-p <prompt> --output-format stream-json`；`-r` |
  | `deveco` | run --format json（one-shot） | `run --format json --dangerously-skip-permissions <prompt>`；`--session` |
  | `copilot` | dotted 事件 JSONL（one-shot，专用 codec） | `-p <prompt> --output-format json --allow-all --no-ask-user`；`--resume`；delta 与 result 去重 |
  | `pi` | 长驻 rpc | `pi --mode rpc --session <file>`（stdio JSON 行）；会话文件即接回指针（不存在则开新文件），`prompt` 发起，带 `streamingBehavior: steer` 的 `prompt` 引导，`abort` 中断；扩展弹出的对话框一律取消 |
  | `openclaw` | 整块 JSON 结果文档（one-shot，专用 codec） | `agent --local --json --session-id <id> --message <prompt>`；整块解析 payloads+meta，NDJSON 兜底 |
  | `codex` | 长驻 app-server | `codex app-server`（JSON-RPC）；`thread/start` / `thread/resume` 续接，`turn/steer` 引导，`turn/interrupt` 中断 |
  | `opencode` | 长驻 serve | `opencode serve`（只监听回环、随机密码）；`POST /session` 新建（放行全部权限、禁用 question 工具），`GET /session/{id}` 存在即接回；`prompt_async` 发起与引导，`abort` 中断，`/event` 事件流还原对话；自定义参数追加到 `serve` |
  | `deepseek_harness` | 长驻 ACP | `dsh --profile acp`；模型从分组选项解析并通过 `session/set_config_option` 选择 |
  | `antigravity` | 长驻 ACP | `agy acp`（需 1.5 及以上）；先 `authenticate`（有 `GEMINI_API_KEY` 时用 `gemini-api-key`，否则用已保存的 Google 登录），模型与思考强度通过 `session/set_config_option` 选择；回复正文里的 `⚠ agent executor error:`（模型 API 报错）按失败结束本轮 |
  | `kimi` / `hermes` / `kiro` / `qoder` / `grok` / `trae` | 长驻 ACP | CLI 原生 ACP over stdio（`… acp` / `--acp` / `agent … stdio`） |

- **能力契约**：每个会话以 `Capabilities()` 声明桥接据以决策的能力，只放桥接真正读取的字段：
  - `Steer`：会话实现 `provider.Steerer`，运行中的这一轮能直接接收追加输入。
  - `Resume`：用本会话的 `SessionID` 作为 `OpenOptions.ResumeSessionID` 重新打开，能接回同一原生对话。one-shot 各 codec、`codex`、`opencode`、`pi` 与 `cursor` 恒为真；ACP 家族取决于 `initialize` 的声明：有 `sessionCapabilities.resume` 时用 `session/resume`（不回放历史，如 `deepseek_harness`、`kimi`），否则有 `loadSession` 时用 `session/load`（回放的历史不转发给客户端，如 `trae`），都没有则为假。Agent 拒绝接回（会话已不存在）时改开新会话。
  - 两项都随 `connected` 帧的 `capabilities` 与 `/capabilities` 的 `session.steer` / `session.resume` 下发。
- **运行中引导（steer）**：`Capabilities().Steer` 为真时，可把一条输入送进正在运行的这一轮。
  - 原生实现：`codex` 走 `turn/steer`，带 `clientUserMessageId`，回执超时则按这个 ID 查本回合是否已记录这条输入，已记录即算送达，回合已结束且未记录才报 `no_turn`；`opencode` 在运行中再发一次带自生成 `messageID` 的 `prompt_async`，下一步并入，回执超时则按这个 ID 查会话里是否已有这条消息，有即算送达、确定没有才报失败，这一轮直到每条已发送的输入都有回复才结束；`pi` 用带 `streamingBehavior: steer` 的 `prompt`，在下一次模型调用前并入，恰在收尾时到达的会另起一轮，这一轮直到 Agent 收下全部输入才结束，回执超时不报失败，由迟到的应答决定这一轮的结果，回合已结束才收下的输入会被撤回（中止或清队），不会混进下一轮；`claude_code` / `codebuddy` 本轮 stdin 保持打开，引导写成下一条 stream-json 用户消息，CLI 以 `isReplay` 回显确认，只有全部已发送的输入都被确认后的 `result` 才结束这一轮；`cursor` 用 SDK 的 `run.steer`，Cursor 并入当前 run 或排成紧接着的跟进 run 都算送达，这一轮到最后一个 run 结束才结束；Cursor 在 run 的下一步才并入，可能要等一个很长的工具调用，所以不设超时，等到并入或 run 结束（run 结束时没并入的输入由 Cursor 退回，结束后 10 秒仍无应答也按退回处理），退回时报 `declined`。
  - WS 协议：`{"op":"steer","opId":<目标轮>,"steerId":…,"text":…,"images":[…]}` → `op:steer_ack`（`status`：`delivered` / `declined` / `unsupported` / `no_turn` / `failed`；`declined` 是 Agent 退回了输入，这一轮照常继续，平台把输入排在它之后，不中断；`unsupported` 是这一轮不能接收输入，平台中断后再发）；送达后在目标轮的事件流里追加 `user_steer`（文本与附件预览），随该轮持久化。
  - 不支持的会话由平台改为"中断当前轮并把这条输入排到队首"。
- **会话生命周期**：更换 Agent 进程时，桥接按用途决定是否接回原生对话。
  - 换模型 / 思考强度 / 速度档位（`POST /api/model`）：`Resume` 为真则带原会话 ID 重开，响应里 `resumed: true`，平台不再补发对话记录；可见聊天记录保留。
  - 新开上下文（`/new`、`/compact`、`restart_agent`）：总是新对话。
  - 长驻进程意外退出：`Resume` 为真时 10 分钟内最多自动重启 3 次并接回原会话，正在跑的那一轮按失败收尾，排队消息在新进程上继续；否则照旧广播 `agentExited`。
  - 长驻进程回合前重建：沙箱从休眠中恢复（墙上时间比单调时钟多走 30s 以上，即 E2B 暂停又恢复），或进程已运行超过 `SANDBOX_AGENT_MAX_AGE`（默认 `6h`，`0` 不限）时，下一轮开始前重建进程并接回原会话，避免沿用已经断开的模型 / MCP 连接。不能接回会话的 Agent 不重建。
  - 回合被中断（用户停止或看门狗）后，长驻会话等 Agent 真正停下再返回，下一条消息不会与仍在运行的回合重叠；Agent 在 15s 内不响应中断则关闭进程，按上一条接回原会话（`codex`、`opencode`、`pi`、`cursor` 与 ACP 家族一致）。`cursor` 的 run 在 Cursor 存下第一个检查点前被停下时，Cursor 不保留这次输入，桥接把它并进下一条消息重发。
  - 后端进程重启：后端退出前关闭所有会话的 Agent 进程（`opencode serve` 在独立进程组，不会随后端退出），不触发自动重启，指针保留供下一个后端接回。default 会话的原生会话指针（Agent、工作目录、会话 ID）存于 `~/.grasp/agent-session.json`，与各 Agent 的会话文件同在家目录；重启后的第一个 Agent 在同一 Agent 与目录下接回它，`connected` 帧带 `resumed: true`，平台据此不再补发对话记录。新对话会覆盖指针，不能接回的会话不留指针。
  - 配置变更：`connect` 带来不同的 MCP 列表时重开进程并接回原会话，可见聊天记录保留（不带 MCP 的 connect 沿用现有列表）；会话声明的启动配置文件（`provider.ConfigReader`，`codex` 为 `CODEX_HOME` 下的 `auth.json` 与 `config.toml`，`opencode` 为其配置目录下的 `opencode.json(c)` / `config.json` 与数据目录下的 `auth.json`）有变化时，下一轮开始前重建进程并接回原会话，平台续期的 Codex 设备码登录因此立即生效。新会话使用独立的聊天进程和会话指针。
  - 自动重启或重建没能接回原会话（如原会话文件已不在）时，下一轮的 `prompt_done` 带 `sessionReset: true` 与 `previousSessionId`，平台据此补发对话记录，与 one-shot 的 resume 回退一致。
- **回合终态**：`prompt_done` 表示 Agent 与它派生的子 Agent 都已停下，服务端据此结束当前回合。
  - `codex`：`turn/completed` 后，若本线程经 `spawnAgent` 或 `subAgentActivity`（`started`，以及唤醒空闲子 Agent 的 `interacted`）派生、按 `collabAgentToolCall.agentsStates` 仍在运行的子 Agent 用 `thread/read` 查到还是 `active`，就等它们停下再发 `prompt_done`，期间显示"等待 N 个子 Agent 完成"。只有 app-server 答复线程不存在（`-32600`）才不再等；其它错误按状态未知继续等，由回合看门狗兜底。回合被中断时，先用 `thread/turns/list` 取各子线程进行中的回合并 `turn/interrupt`，确认都停下后才发 `prompt_done`；`InterruptGrace` 内确认不了就结束 app-server，由 Bridge 复活。子线程自己的通知不会结束父回合。
  - `opencode`：会话空闲后，若本会话的子会话（子 Agent）在 `/session/status` 里仍在运行，就等它们停下再发 `prompt_done`，提示与中断语义同 `codex`（逐个 `abort` 本会话与忙碌的子会话并轮询到空闲）；状态读不到时按未知继续查询。提交回合没收到回执时，同样先中断并确认空闲再结束回合。
  - `pi`：`agent_end` 带 `willRetry: true` 时回合不结束，以 Pi 自动重试的结果为准（重试成功则不报上一次的错误；在退避期间放弃或被取消时以 `auto_retry_end` 收尾）。下一轮的 `prompt` 若因上一轮仍在收尾被拒绝，等 Pi 空闲后重发一次。
  - `cursor`：以 run 的 `wait()` 为界（引导排出的跟进 run 也算在内）；用量取自 run 结果的 `usage`，没有时累加各次 `model-call-completed`，被中断的回合标为部分用量。
  - one-shot：回合以 CLI 进程退出为界，`claude_code` 在 `-p` 下会先等后台任务（上限 `CLAUDE_CODE_PRINT_BG_WAIT_CEILING_MS`）。
  - ACP 家族：以 `session/prompt` 的应答为界。`antigravity` 与 `grok` 的用量取自该应答（`antigravity` 读 `usage`，`grok` 读 `_meta.usage` 的按模型明细）；两者对"输入是否含缓存、输出是否含思考"的口径不同，按 `totalTokens` 判断后换算成互不重叠的四项。被中断的回合同样带回已完成模型调用的用量（标为部分用量）。其余 ACP Agent 不上报用量。
- **验证状态**（务必据实使用，勿把"已接线"当成"已验证"）：
  - ✅ **已验真**：`cursor`（`@cursor/sdk` 用真实密钥跑通工具调用、跨进程接回、换模型与思考强度 / fast、引导、中断与用量）、`gemini`/qwen 系（对真实 stream-json 抓样解析全绿）。stream-json codec 已同时兼容两种方言：顶层 thinking + camelCase 用量，以及 content-block thinking（`thinking` 字段）+ `tool_use_id` 关联 + snake_case 用量（claude/codebuddy/qwen）。
  - 🟢 **专用 codec 已落地（按各 CLI 的真实无头契约实现，附单测）**：`copilot`（dotted 事件 + `data.deltaContent`/`content`，delta 与最终 message 去重、toolRequests/tool.execution_complete、合成 result 取 session/exit）、`openclaw`（整块 JSON 结果文档：payloads[].text + meta.agentMeta 的 session/model/usage，NDJSON 事件兜底）。这些 codec 结构已对齐公开字段，仍建议真机各跑一轮抓样复核。
  - 🟡 **结构对、待真机确认**：`claude_code` / `codebuddy`（与 qwen 同族方言，已按其字段解析）、`deveco`（`run --format json` 的 `type`+嵌套 `part`；tool_use 事件含 `state` 时同时透出 tool_result）。
  - ✅ **`pi`**：rpc 事件的解析由真实运行录下的事件（引导、中断）回放测试锁定，并用 DeepSeek 端到端跑通工具调用、引导、中断与跨进程接回。
  - ✅ **`opencode`**：serve 事件流的解析由真实运行录下的事件（工具回合、引导、中断）回放测试锁定，并用 DeepSeek 端到端跑通工具调用、引导、中断与跨进程接回。
  - ⚙️ **ACP 家族**（`kimi`/`hermes`/`kiro`/`qoder`/`grok`/`trae`）：走已验证的长驻 ACP 通道；其中非 `trae` 的 argv/config 为按公开事实拼装，需真机校准。

- **选型**：`AGENT_PROVIDER` 指定 provider（未设置时默认 `cursor`）。
  `CONFIG_ROOT` 覆盖 provider 的默认配置根。`/api/capabilities` 的 `agent.runtime` 与
  `session.tokenUsage` 均据当前 provider 与会话实况声明。
- `prompt_done.usage` 按模型报告本轮增量。`connected` 中的累计值只供连接恢复使用。未上报时省略 `usage`，实测零用量保留模型对应的空计数对象。中断或计数不完整时，已有数据带 `usagePartial=true`。

## 本地只读核对用量

1. 在 Runner 本地对原生日志使用只读副本。按原生会话和回合整理计数，保留结束时间、状态及可映射到平台操作号的标识。不要导出消息内容、命令、环境、凭据或原始日志。日志归属不明确时单独标记，避免合并不同线程。
2. Codex 从 `thread/tokenUsage/updated` 读取 `total` 和 `last`。先把输入拆成非缓存输入、缓存读取和缓存写入。输出已含推理，用四项的和核对总量。每个原生线程独立维护上次确认的四项累计值。相同快照增量为零，跳过回退或乱序的快照并标记待核对。中断时保留已确认增量。只有新线程才用首条有效的 `total - last` 推算起点。原线程恢复时若缺少可信检查点，首条通知可能是上轮重放，即使本轮正常完成也只把它用作基线。只有一条有效快照时用量未知，有后续增长时只计入可核实的差值，并标记为部分用量。若首条确属本轮请求，该请求可能少计。保存的最新累计值可用于后续回合。
3. OpenCode 按同一原生会话的 `messageID` 和 `part.id` 对 `step-finish` 去重。Claude Code 按会话和模型维护累计值，后续增长先抵扣已计入的部分用量，再计入本轮。具体规则见 [Codex](../internal/provider/codex/usage.go)、[OpenCode](../internal/provider/opencode/server_events.go) 和 [Claude Code](../internal/provider/oneshot/ledger.go)。
4. 按操作号把增量与单条消息、会话合计及相同统计时段的用量明细核对。相同操作号的重复投递只对照一次。优先用原生回合 ID 和平台操作号匹配，只有结束时间证据的记录需人工复核。保留核对日期、适配器版本、脱敏标识、四项差异、完整性和证据来源。核对过程不更新检查点、账本或收据，历史更正需另行审核和留痕。原生计数不能证明供应商的实际收费。

从 `sandbox-gateway/sandbox` 目录运行脱敏固定样例回放，测试只使用临时目录。

```bash
go test ./internal/provider/{codex,opencode,streamjson} -run 'Test(NativeUsage|ReplayedStepUsage|ClaudeResumedTotal)' -count=1
```

## 开发与构建

```bash
go build ./...
go test ./...
```

前端为原生 **ESM**，修改 `web/static/` 后刷新页面即可（无需单独打包步骤）。

## 参考

- [Cursor 文档 · Agent Client Protocol (ACP)](https://cursor.com/cn/docs/cli/acp)
