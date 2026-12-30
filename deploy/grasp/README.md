# Grasp 后端(Go)

服务端按账户管理项目和工作区。一个项目最多有一个活动沙箱，每个会话单独绑定编码工具和凭据。消息按会话排队，断线后按请求编号查询回执。

## 沙箱与会话

- [项目和工作区](../../docs/content/guide/workspaces.md)说明并发编辑、代码起点、部分重试与恢复策略。
- [内置工具](../../docs/content/help/grasp-tool.md)说明侧聊、产物和预览工具的授权。侧聊的创建、列表、发送与读取四项权限默认关闭，可在 Agent Studio 分别开启。
- [模块边界](../../docs/content/guide/modules.md)及各插件的 `architecture.json` 定义运行时服务和持久化职责。

## ACP 后端怎么用

各后端的 Key 统一保存在**平台凭据**中，编码工具厂商授权与通用模型 API 账号分别保存。
先在「模型」中保存编码工具、凭据和上游模型的具名配置，再让 Agent 绑定该配置，并选择允许切换的模型组。
下面的 CLI 环境变量仅说明运行时注入结果；站点等选项可由 Agent env 管理，模型路由以保存的配置为准。
Codex 平台授权使用登录文件，启动前写入沙箱 `auth.json`。

| acpBackend | 沙箱内 CLI | 默认 configRoot | 容器内鉴权变量 |
|------------|------------|-----------------|----------------|
| `cursor` | `@cursor/sdk` 本地 Agent（常驻，Node 桥接） | `/root/.cursor` | `CURSOR_API_KEY` |
| `claude_code` | `claude -p --output-format stream-json` | `/root/.claude` | `ANTHROPIC_API_KEY` |
| `codebuddy` | `codebuddy -p --output-format stream-json` | `/root/.codebuddy` | `CODEBUDDY_API_KEY` |
| `trae` | `traecli acp serve` | `/root/.trae` | `TRAECLI_PERSONAL_ACCESS_TOKEN` |
| `opencode` | `opencode serve`（常驻） | `/root/.config/opencode` | 厂商原生 Key(由 `OPENCODE_API_KEY` 映射) |
| `codex` | `codex app-server`（常驻，JSON-RPC） | `/root/.codex` | 登录文件 `{configRoot}/auth.json`（不注入环境变量） |
| `deepseek_harness` | `dsh --profile acp` | `/root/.dsh` | `DEEPSEEK_API_KEY` |

Agent Studio 的 Env 页会按当前后端提示所需 Key;CodeBuddy / Trae 另有「站点」下拉,
写入 `GRASP_*_REGION`(运行时再规范化成官方变量)。OpenCode 另有厂商 / API Base / model
(`GRASP_OPENCODE_PROVIDER`、`GRASP_OPENCODE_BASE_URL`、`ACP_BRIDGE_MODEL`)。

### Cursor

1. Meta:`acpBackend = cursor`(默认)。
2. 平台凭据「Cursor API Key」保存 Key(来自 Cursor Dashboard / CLI 登录后的 API Key)。

无「国际/国内站」区分;全球一套端点。

### Claude Code

1. Meta:`acpBackend = claude_code`。
2. 平台凭据「Claude Code API Key」保存 Key(来自 Anthropic Console)。
3. 可选透传(平台不改写):Agent env 中的 `ANTHROPIC_BASE_URL` 等网关变量。

### CodeBuddy

1. Meta:`acpBackend = codebuddy`。
2. 平台凭据「CodeBuddy API Key」保存 Key。
3. **必须选对站点**(Key 与站点绑定;错站会 401 `not_found`)。在「新建模型组」选择平台凭据时一并选择站点(国际站 / 国内站 / iOA),
   模型组保存的站点(`toolSettings.site`)覆盖 Agent env 里的 `GRASP_CODEBUDDY_REGION`;Agent env 里手动写的 `CODEBUDDY_INTERNET_ENVIRONMENT` 仍然优先;
   未设置站点的旧模型组仍按下表读取 Agent env:

| 站点 | Agent env | 运行时效果 | Key 获取 |
|------|-----------|------------|----------|
| 国际站(默认) | `GRASP_CODEBUDDY_REGION=public` 或不写 | `CODEBUDDY_INTERNET_ENVIRONMENT=public` | https://www.codebuddy.ai/profile/keys |
| 国内站 | `GRASP_CODEBUDDY_REGION=internal` | `CODEBUDDY_INTERNET_ENVIRONMENT=internal` | https://copilot.tencent.com/profile/ |
| iOA | `GRASP_CODEBUDDY_REGION=ioa` | `CODEBUDDY_INTERNET_ENVIRONMENT=ioa` | https://tencent.sso.copilot.tencent.com/profile/keys |
| Staging | `GRASP_CODEBUDDY_REGION=staging` | `public` + 写入 `{configRoot}/settings.json`(`envRouteMode=staging`, endpoint=`https://staging-codebuddy.tencent.com`) | https://staging-codebuddy.tencent.com/profile/keys |

也可直接写官方变量 `CODEBUDDY_INTERNET_ENVIRONMENT`;**显式官方变量优先于区域别名**。
不要只设 `CODEBUDDY_BASE_URL` 指向 staging——CLI 会打错 chat 路径;请用 `REGION=staging`
让平台写 `settings.json`。

```json
{
  "acpBackend": "codebuddy",
  "env": {
    "GRASP_CODEBUDDY_REGION": "staging"
  }
}
```

### Trae

1. Meta:`acpBackend = trae`。
2. 平台凭据「Trae API Token」保存 CLI 登录令牌(须含 `trae-lt-` 前缀;注入沙箱时写成 `TRAECLI_PERSONAL_ACCESS_TOKEN`)。
3. 令牌在 Trae 企业控制台 **个人信息 → 访问令牌 → CLI 登录令牌** 生成
   (见 [CLI 登录令牌](https://docs.trae.cn/cli_login-token);旗舰版)。
4. 站点:在「新建模型组」选择平台凭据时选择;模型组的站点覆盖 Agent env 里的 `GRASP_TRAE_REGION`;手动写的 `TRAECLI_HOST`(如企业专属域名)仍然优先。
   未设置站点的旧模型组按下表读取 Agent env:

| 站点 | Agent env | 运行时效果 |
|------|-----------|------------|
| 国内站(默认) | `GRASP_TRAE_REGION=cn` 或不写 | 不强制 `TRAECLI_HOST`(镜像按 `docs.trae.cn` 安装) |
| 国际站 | `GRASP_TRAE_REGION=intl` | `TRAECLI_HOST=https://www.trae.ai` |

企业专属域名可直接设 `TRAECLI_HOST=https://your-corp.example`;**显式 host 不会被区域别名覆盖**。

```json
{
  "acpBackend": "trae",
  "env": {
    "GRASP_TRAE_REGION": "intl"
  }
}
```

### OpenCode

1. 平台凭据中的「OpenCode CLI」保存官方 Key，域为 `tool_auth` / `toolId=opencode`。OpenCode（`opencode/<模型>`）与 OpenCode Go（`opencode-go/<模型>`）是两套订阅：各存一把同类型钥匙，用别名区分。一份模型配置只绑一把钥匙。保存时不核对钥匙属于哪一家，配错要到运行才失败。第三方模型服务的 Key 仍保存在「API 账号」。
2. 创建模型配置，选择 OpenCode CLI 和所需授权。官方模式可以使用 `opencode/<模型>` 或 `opencode-go/<模型>`，目录更新后两边都会出现。同一配置的主模型与辅助模型必须同属一家。没有非空模型时仍只启用 `opencode`；主模型留空但辅助模型全是 Go 时只启用 `opencode-go`。API 账号模式仍使用所选连接的原始模型 ID。
3. 官方模式只注入选中的 Key，映射为 `OPENCODE_API_KEY`。非空模型全属 Go 时，隔离配置只启用原生 `opencode-go`；全属 Zen 或没有非空模型时仍只启用 `opencode`。不覆盖该 provider 的原生模型 SDK 与端点。旧全局、项目配置和账号不会覆盖路由；独立 data/state 目录保留会话历史。该模式要求 OpenCode >=1.4.1，不兼容的 CLI 会明确报错。
4. API 账号模式继续按所选协议生成连接适配器，不复用厂商授权；模型 ID 中的 `/` 原样保留。厂商文档见 https://opencode.ai/docs/providers/ 与 https://opencode.ai/docs/go/

```json
{
  "name": "OpenCode 官方模型",
  "backend": "opencode",
  "binding": {
    "kind": "platform",
    "credentialId": "已保存的 OpenCode 厂商凭据 ID"
  }
}
```

### Codex

1. 在模型配置中选择 Codex，使用平台授权或兼容的 Responses API 账号，再让 Agent 绑定该配置。
2. 平台授权在平台凭据「Codex Login File」保存登录文件；通用 API Key 保存在「API 账号」，不能粘贴到登录文件字段。
3. 平台模式启动前把登录文件写到配置目录的 `auth.json`，不注入 `OPENAI_API_KEY`；缺文件时拒绝启动。API 账号模式使用明确选择的连接与模型。
4. 平台模式一轮结束后若登录文件更新，加密写回同一条凭据；登录被拒绝或无法刷新时不写回。

### DeepSeek Harness

1. 在「用编码工具」路径选择 **DeepSeek Harness**，或设置 Agent 的 `acpBackend = deepseek_harness`，使用原生 `dsh` 执行。
2. 平台凭据「DeepSeek Harness」保存官方 DeepSeek Key，创建模型配置时选择该授权；运行时把 `GRASP_DEEPSEEK_API_KEY` 映射为 `DEEPSEEK_API_KEY`，固定使用官方原生路由。通用模型 Key 保存为 API 账号，并通过兼容连接模式使用。
3. 官方模式默认 `deepseek-flash`，也可在模型配置中选择 `deepseek-v4-pro`。沙箱通过 ACP `session/set_config_option` 应用模型，不向 `dsh` 传 `--model`。
4. `CONFIG_ROOT` 映射为 `DSH_HOME`。生成的 `AGENTS.md` 合并角色指令和显式 `alwaysApply: true` 的规则，保留条件规则原文件与完整 `skills/`。stdio/HTTP MCP 经 ACP 创建会话时传入。
5. 沙箱镜像预装固定版本 `@deepseek-ai/dsh@0.2.1-rc.2`，需要 `IMAGE_LEVEL >= 2`。按服务端、沙箱镜像的顺序发布；已有旧镜像中的运行时热更新不会安装 dsh。

dsh ACP 文本按已提交的消息块推送，`usage_update` 仅表示上下文占用，不计入输入/输出/缓存 token 统计。每轮输入/输出/缓存用量改为读取固定版本 dsh 的 `tokenUsage` 会话投影缓存，按轮差分后随 `prompt_done.usage` 上报：缓存未落盘或会话无模型调用时省略 `usage`，帧结构与旧版一致；子代理会话的用量不在主会话投影内，暂不汇总。会话续接遵循现有 ACP bridge 生命周期：网络或服务端重连可复用仍存活的会话，bridge 重启后的自动会话恢复尚未接入。

### Kimi Code

- 使用 [Kimi Code 订阅控制台](https://www.kimi.com/code/console) 创建的 API Key，保存为工作区的 Kimi Code 凭据。国内站连接 `https://api.kimi.com/coding/v1`，国际站连接 `https://api.kimi.ai/coding/v1`。
- 模型使用订阅版 ID：`k3.1-pro`、`k3.1-pro-highspeed`、`k3`、`k3-256k`、`kimi-for-coding`（K2.8 Preview）和 `kimi-for-coding-highspeed`（K2.7 Code Highspeed），实际访问权限由订阅决定。旧配置中的 `kimi-k3.1-pro`、`kimi-k3.1-pro-highspeed` 和 `kimi-k3` 会映射到对应订阅模型。
- 除 K2.7 Code Highspeed 外，上述模型提供 `low` / `high` / `max` 思考强度。Conversation 默认使用模型提供的 `max`，没有 `max` 时使用列表最后一档。修改在下一轮应用，原生 ACP 确认后再请求模型；并行聊天的模型和强度配置独立保存。

### 模型目录与 会话设置

- `GET /api/installation/model-connections/:connectionId/models` 使用该连接绑定的 API 账号读取模型目录，仅返回 ID、名称和明确提供的能力信息，不写入连接的模型列表。标准模型目录不可用时返回 `{ "models": [], "error": "..." }`，可重试或手动填写；只有保存配置时选中的模型会追加到账号。
- 创建 会话时可传 `reasoningEffort`；`POST /api/conversations/:id/model` 可单独提交 `modelId`、`reasoningEffort` 或同时提交。省略模型会保留当前模型，空强度表示默认。仅接受当前模型及适配器提供的档位，明确的 `reasoning:false` 优先。
- 模型与强度设置在下一轮开始前共同应用；失败恢复已确认设置，不影响正在运行的一轮。旧运行时继续支持模型选择，但不接受其未公布的非默认强度设置。

### 速查:凭据键 → 容器变量

| acpBackend | 平台凭据键 | 容器内 CLI 变量 |
|------------|------------|-----------------|
| `cursor` | `GRASP_CURSOR_API_KEY` | `CURSOR_API_KEY` |
| `claude_code` | `GRASP_CLAUDE_API_KEY` | `ANTHROPIC_API_KEY` |
| `codebuddy` | `GRASP_CODEBUDDY_API_KEY` | `CODEBUDDY_API_KEY` |
| `trae` | `GRASP_TRAE_API_KEY` | `TRAECLI_PERSONAL_ACCESS_TOKEN` |
| `opencode` | `GRASP_OPENCODE_API_KEY` | 按厂商映射(`OPENAI_API_KEY` 等) + `OPENCODE_API_KEY` |
| `codex` | `GRASP_CODEX_AUTH_JSON` | 无（写入 `/root/.codex/auth.json`） |
| `deepseek_harness` | `GRASP_DEEPSEEK_API_KEY` | `DEEPSEEK_API_KEY` |

## 环境变量

Grasp、gateway 与箱内运行时的配置项、默认值和 E2B 最小清单见
[Grasp 与沙箱配置](../../CONFIGURATION.md)。下面列常用项；完整环境变量矩阵由代码生成，见
[CONFIGURATION.md](../../docs/reference/CONFIGURATION.md)。表中默认值指直接启动 Grasp，Compose 可能显式覆盖。

| 变量 | 默认 | 说明 |
|------|------|------|
| `GRASP_PORT` | `8080` | HTTP 端口 |
| `GRASP_DB_DRIVER` | `postgres` | 数据库驱动，可显式选择 `mysql` |
| `GRASP_DB_DSN` | 本机 `15432` 端口的 `grasp` 库 | 自定义 PostgreSQL 连接或 MySQL DSN |
| `GRASP_SANDBOX_POOLS` | 必填 | 此项可由 YAML 的 `sandbox.pools` 提供，每池指定 `id`、`control_url` 和 `api_key_env`，HTTPS 可选 `ca_file` |
| `GRASP_SANDBOX_DEFAULT_POOL` | 单个网关时自动选用 | 多网关时必须指定默认 ID，已有沙箱保持原绑定 |
| `GRASP_SANDBOX_MEMORY_MB` | `0`（跟随网关） | 新沙箱内存覆盖；环境变量 > 设置页保存值 > YAML > 默认。E2B 须匹配模板内存 |
| `GRASP_SANDBOX_ENV` | — | 通用 `K=V,K2=V2` 环境变量,注入每个沙箱(厂商无关;含密钥键时启动失败) |
| `GRASP_CHAT_IDLE_SEC` | `1200` 秒 | 无输出且无 CPU/IO 活动的时限，续跑一次仍无活动则中断；设置后设置页只读 |
| `GRASP_SANDBOX_CREATE_TIMEOUT_SEC` | `1200` 秒 | 等待沙箱创建就绪的时限，应不小于 gateway finalize 时限 |
| `GRASP_SANDBOX_RUNTIME_BUNDLE` | `/app/sandbox-runtime/sandbox-runtime.tgz` | 下发给沙箱的运行时包，服务端镜像已内置；直接运行二进制时提供实际构建路径 |
| `GRASP_MCP_LISTEN` | `:8094` | 独立的 Runner HTTP 监听，修改后重启 |
| `GRASP_MCP_ADVERTISE` | `http://host.docker.internal:8094` | Runner 可达的受限 HTTP(S) 源地址。留空使用独立监听端口。启动包由本池 Gateway 交付 |
| `GRASP_GITHUB_OAUTH_CLIENT_ID` | 空 | 填入已启用 Device Flow 的 GitHub OAuth App 的 Client ID，允许在凭据页使用 GitHub 登录。发布版和开发版 Compose 均从 `.env` 读取，留空时可手动粘贴 Token |
| `GRASP_STORAGE_S3_BUCKET` | 必填 | 所有业务文件共享的 S3 兼容桶 |

> 仓库地址和凭据来自用户选择的仓库。项目内授权的会话共享仓库文件，凭据由平台凭据页面管理。

## 配置与存储

产物与消息负载的正文保存在 S3 兼容存储中，数据库保存引用。备份与恢复要求见 [文件存储](../../plugins/storage/FILE_STORAGE.md)。

容器默认使用 [PostgreSQL](../../CONFIGURATION.md#使用-postgresql)。Compose 和 Kubernetes 示例分别为控制面与 Gateway 创建独立的数据库和账号。
运行时通过环境变量和 `CONFIG_PATH` 指向的单个 YAML 文件提供配置。

- 进程读 `CONFIG_PATH`(默认 `config.yaml`,也可作为首个命令行参数传入)指向的 YAML,
  解析为类型化结构(`cmd/grasp/config/config.go`),并经 `cmd/grasp/config/watcher.go` 监听
  文件目录,文件被替换后防抖 1s 重载(`atomic.Pointer` 原子替换;`server.port` /
  数据库连接设置等需要重启的项变更时打 WARN)。
- Kubernetes 部署时通常把 YAML 写入 ConfigMap,以只读卷挂到
  `/etc/config/config.yaml`;主容器读它。配置示例见 `config.example.yaml`。
- 优先级 **显式环境变量 > 配置文件 > 代码默认值**。可以只用环境变量提供配置。单机和集群均需数据库、Redis 和 S3 兼容存储，详见[初始化与启动](../README.md#初始化与启动)。
- 设置页管理的参数另有持久化覆盖：**环境变量 > 设置页保存值 > 配置文件 > 默认值**。
  例如，在 E2B Compose 中显式指定 `GRASP_SANDBOX_MEMORY_MB` 后，设置页的内存控件只读。

配置文件会严格校验字段名，建议从 [config.example.yaml](config.example.yaml) 开始。使用 `database.driver` 和 `database.dsn` 配置数据库连接，通过 `storage.s3` 配置对象存储。在 `sandbox.pools` 中登记各网关的 `id`、`control_url` 和 `api_key_env`，多池部署还需设置 `sandbox.default_pool`。

> GitLab/代码托管**不在**这份服务端配置里：仓库地址和凭据选择走「设置 → 仓库」，凭据本身只走
> 平台凭据 UI，不是平台级配置。

环境变量覆盖(env 优先级最高,上表对应字段):`GRASP_PORT`、`GRASP_DB_DSN`、
`GRASP_STORAGE_S3_BUCKET`、`GRASP_MCP_ADVERTISE`、
`GRASP_SANDBOX_POOLS`、`GRASP_CHAT_IDLE_SEC` 等。沙箱镜像不在本服务配置，由 sandbox-gateway 决定。

> **ACP 与 Git 鉴权只来自平台凭据**:各后端 API Key 与 Git Token / SSH 从平台凭据解析后按需传给对应的会话或仓库，不进平台配置或镜像。Agent Studio 不继承工作区 env。

完整选项表见 [`CONFIGURATION.md`](../../docs/reference/CONFIGURATION.md)。公开发布栈见仓库根
`compose.release.yaml` 与 `./release-smoke.sh`；镜像发布见 `.github/workflows/publish-image.yml`。

### VNC 预览（沙箱内置）

应用预览和沙箱控制台的 noVNC 使用 `universal-sandbox` 镜像内置的 VNC 栈。浏览器 MCP 通过 MCP 配置启用。发布版默认使用配套镜像。开发时在仓库根目录运行 `./start.sh sandbox`，即可使用[沙箱 Dockerfile](../../sandbox-gateway/sandbox/Dockerfile) 构建本地镜像。

CDP `:9222` / noVNC `:6080` **不是**对外 data-plane（无应用层鉴权，不 publish
到宿主/LB）。用户只经本服务 WebSocket：

- `GET /sandbox-vnc/:sandboxId/ws`：每个沙箱只有这一个桌面地址，桌面上就是 Agent 用 chrome-devtools MCP 操作的那个浏览器；当前应用预览显示在这个桌面里，不再有按端口的 VNC 地址。

桌面 WebSocket 通过 `ProjectSandboxAccess` 验证登录账号与沙箱所属项目的所有者一致。Pick、导航和 RFB 共用这条连接。有网关命名端点时，缺少内部地址会终止连接。

### 会话预览和内嵌页面

应用预览代理使用 `/preview/:sessionId/:port/*path`。代理按会话和端口解析服务地址，检查对应的沙箱或预览注册。前端应直接使用服务端返回的预览地址。

内嵌聊天、产物列表、图片和演示页使用 `/embed/sessions/:sessionId/` 下的 `chat`、`artifacts`、`image`、`demo`。页面通过 `POST /embed-api/session` 用一次性票据换取绑定该会话的凭据。主站登录态和嵌入页面的凭据分别校验。

## 初始化数据

使用独立空库启动。新账号的项目列表为空。先调用 `POST /api/projects` 创建项目，再用 `projectId` 创建会话。旧版数据库不会自动转换，请保留原版二进制、数据卷和密钥以便回退。

## 运行(真实沙箱)

本地开发可在仓库根目录运行 `./start.sh dev -d` 启动整套服务。若单独运行 Server，请先按[部署说明](../README.md)准备依赖和环境变量，并确保 Docker Gateway 已运行且可用。示例配置中 Gateway 的控制地址为 `http://127.0.0.1:8090`，由 Gateway 选择沙箱镜像（如 `SBGW_DOCKER_IMAGE=universal-sandbox:local`）。单独启动的 Server 使用空闲的 `8080` 端口。

```bash
GRASP_PORT=8080 \
go run ./cmd/grasp deploy/grasp/config.yaml
```

先在平台凭据 UI 保存 `acpBackend` 对应的鉴权，可附带 Git 凭据。
CodeBuddy / Trae 站点等非敏感选项的 env 写法见上文「ACP 后端怎么用」。

调用 `POST /api/conversations` 时指定 `projectId`。省略 `spaceId` 会使用项目默认工作区。手动创建的会话从空白开始。发送消息时附上唯一的 `clientMessageId`，重连后通过 `GET /api/conversations/:id/receipts/:clientMessageId` 查询回执。同一请求重试时保留原编号和内容。

产物、预览、嵌入页面和审计事件通过 `sessionId` 关联会话。主会话和侧聊共用工作目录、沙箱与产物集合。服务端按当前会话确定可读范围。将 `versionId` 作为 `artifact_id` 传给 `get_artifact` 即可取回固定版本。用户可在页面跨工作区分享指定版本并撤回。

主会话可用 `create_session(agentName, requestId)` 创建空侧聊，用 `list_sessions()` 查看状态，再用 `send_message(sessionId, message, requestId)` 向自己的侧聊发送最多 2,048 个字符的普通文字。创建与发送分别使用新的请求号，重试同一操作时保留原编号与参数。

主会话用 `get_messages(sessionId, after?, limit?)` 轮询结果，侧聊也可用它读取主会话已发布的文字。以同一会话上次返回的 `nextAfter` 继续读取。`hasMore` 表示尚有未读页，`busy` 和 `waiting` 表示执行与排队情况。侧聊完成后不会唤醒主会话。其他工作区的会话由用户在页面管理。

## Git 接入

在仓库设置里登记地址、默认分支、目录名和提交身份，选择对应的 HTTPS 或 SSH 凭据。使用 SSH 时先配置可信的主机密钥。
项目可以不绑定仓库。多仓库的会话默认从工作区根目录启动，创建工作区时可分别选择起点和分支。
同一目录允许并行写入，编辑同一文件可能相互覆盖。需要隔离时，先提交要共享的改动，再创建工作区。

## 测试

```bash
go test ./...
go test -race ./plugins/conversation/queue ./plugins/projects/workspaces ./plugins/agent-loop/execution/... ./plugins/mcp/host
```

Docker 验收步骤和环境要求见 [共享沙箱集成测试](../../plugins/sandbox/manager/resident/project_integration_test.go)。
