# 统一通用沙箱镜像（Universal Sandbox）

一体化远程开发沙箱镜像，作为平台统一使用的标准镜像。由两份现有镜像合并而来：

- **运行环境**（来自 ai-tool/sandbox）：Ubuntu 22.04、多语言工具链、容器内 **Docker（DinD）**、**SSH**、**code-server**（浏览器 IDE）、DB 客户端（mysql/redis/psql）、Cursor CLI、Claude Code、glab、gh。
- **agent 与代码能力**（来自 code-flow/sandbox）：多后端 **backend**（ACP 桥接服务）、**多仓库 PULL**、多托管商 **git 凭据路由**、**Playwright（Chromium）+ noVNC 预览栈**。

七类 agent 后端 CLI 均已预装，`AGENT_PROVIDER` 单活切换：`cursor`（Cursor CLI）、`claude_code`（原生 Claude CLI）、`codebuddy`（`@tencent-ai/codebuddy-code`）、`trae`（Trae CLI）、`opencode`（`opencode-ai`，常驻 `serve`）、`codex`（`@openai/codex`，常驻 `app-server`）、`deepseek_harness`（`@deepseek-ai/dsh@0.2.1-rc.2`，`--profile acp`）。Codex 使用 `CODEX_HOME/auth.json`，不使用 API Key。
发布一张图 `ghcr.io/cocofhu/universal-sandbox`。本地打薄镜像：`--build-arg AGENT_PROVIDERS=cursor`。

## 镜像与运行时包

镜像只提供**环境**（系统软件、Agent CLI、工具链、code-server、sshd）和启动器 `/grasp-bootstrap.sh`。
Grasp 的逻辑——`startup.sh` 等脚本、`backend` 和 `web/`——打成**运行时包**，
由 Grasp 发布并经本池 Gateway 交付。

- 构建：仓库根 `scripts/build-sandbox-runtime.sh [OUT_DIR]` 产出 `sandbox-runtime.tgz`（可复现，版本 = 内容 sha256）。
  服务端镜像在 `deploy/grasp/Dockerfile` 里构建并内置一份（`/app/sandbox-runtime/sandbox-runtime.tgz`，可用 `GRASP_SANDBOX_RUNTIME_BUNDLE` 改路径）；
  本地开发 `./start.sh dev` 自动构建到 `.devdata/sandbox-runtime/`，改了逻辑后 `./start.sh runtime` 重建，服务端 30 秒内自动加载。
- 新沙箱：本池 Gateway 下发 `GRASP_RUNTIME_URL` 和仅限本次引导的 `SANDBOX_INJECT_HEADERS`。
  容器入口 `grasp-bootstrap.sh fetch` 下载、校验并安装到 `/opt/grasp-runtime/<version>`，切换 `current` 软链后 exec `current/scripts/startup.sh`。
  `/usr/local/bin/backend`、`*.sh` 和 `/usr/local/share/backend` 都是指向 `current` 的软链。
  **没有 `GRASP_RUNTIME_URL` 时容器直接失败退出**：镜像不能脱离 Grasp 单独运行。
- 运行时随新建或冷恢复的沙箱加载。Gateway 管理资源，沙箱内 Runner 主动向本池 Gateway 注册。
- 兼容性：镜像写入 `/etc/grasp-image-level`（来自 `IMAGE_LEVEL`），运行时包 MANIFEST 带 `min_image`。镜像版本不够时 bootstrap 退出码 4，
  日志提示“请重建沙箱镜像”。服务端与镜像一起发布，不支持不带 bootstrap 的镜像。

`grasp-bootstrap.sh` 子命令（`fetch` / `install-stdin` / `version`）与退出码（0 成功 · 1 失败 · 2 用法错误 · 4 镜像版本不够）是与 Grasp 服务端的契约，
改动它们必须同时给 `IMAGE_LEVEL` 加 1。什么时候需要重建镜像：只有系统软件、Agent CLI、工具链、code-server、sshd 或 `grasp-bootstrap.sh` 变了才需要；
其余逻辑改动发服务端即可。

### SSH 初始化与模板兼容

运行时会设置非空 root 密码，并在启动或重载 sshd 前，将 `PermitEmptyPasswords no` 放在主配置的最前面。
OpenSSH 按首次出现的值读取全局选项，因此导入模板在 `Include` 文件中设置的 `PermitEmptyPasswords yes` 不会再触发初始 `none` 认证的 PAM 失败延迟。
公钥登录、密码回退及 PAM 的其他设置保持原有配置。

Grasp 在同一条经过认证的 SSH 连接中安装辅助文件、文件权限并检查可选 MCP 代理。公开版本没有代理主机映射，检查直接返回；配置了映射时，后台进程重定向实际的标准输入、输出与错误文件描述符，避免 SSH 等待后台进程关闭管道。
辅助工具安装失败仍按原有方式降级，后续连接可以重试。

这些改动只使用镜像已有的软件，随服务端运行时包发布，不需要重建环境模板或提高 `IMAGE_LEVEL`。
SSH 启动配置属于 `startup.sh` 的一次性步骤，只对新建或重新执行启动流程的沙箱生效。升级服务端后，运行中的沙箱仍保留已有版本。

### Conversation 沙箱停止后的恢复

Conversation 是常驻沙箱。启动对账会保留已停止、启动中和暂时无法查询状态的 Conversation 沙箱；只有底层明确报告资源不存在，或用户已关闭会话，才清理对应记录。查询错误不代表文件可以删除。

Grasp 的 HTTP 服务就绪后，后台恢复原沙箱，保留 sandbox ID、工作区、MCP token 和产物命名空间。恢复失败保留容器和绑定，定期重试；已经排队的消息在恢复成功后继续执行。新消息也会尝试恢复停止的沙箱。原容器恢复与关闭/失败会话的「重新启动」（创建新沙箱）是不同操作。

运行时包现在同时携带 `scripts/grasp-bootstrap.sh`。升级 server 和 gateway 后，Docker 恢复前会把它复制进原来的已停止容器，修正旧镜像的启动入口；不删除或替换容器。bootstrap 验证已有运行时的校验和、架构和镜像级别后优先复用，避免依赖首次创建时仅在 server 内存中保留 30 分钟的链接。Kubernetes 冷启动前刷新运行时下载链接，保留 `/root` PVC 上的配置和工作区。E2B 使用已有快照的原生恢复流程。

首次创建仍下载运行时；`GRASP_BOOTSTRAP_FORCE_FETCH=1` 可显式要求下载而不复用缓存。子命令、退出码及运行时对镜像的依赖没有变化，因此 `IMAGE_LEVEL` 不变。后续重建镜像会包含新版 bootstrap，现有 Docker 容器的迁移由上述恢复过程完成。

Docker 工作区目前仍在容器可写层，这次修复不会恢复已被删除的容器，也不替代独立存储与备份。

### OpenCode 官方模型目录

使用 OpenCode 官方授权时，运行时会在启动或重建后端会话时同步模型目录并校验所选模型。
同步使用原生 `opencode models <provider> --refresh`，与终端共享 OpenCode 的 XDG 缓存；启动阶段的重复握手可复用原生五分钟有效缓存。
普通聊天回合不执行此预检，Grasp 不会在聊天中按五分钟计时触发刷新。短暂更新失败时，已有可用模型的旧缓存仍可继续使用；没有可用缓存时返回明确的更新失败提示。
模型已弃用或不存在时要求重新选择模型，不自动替换到其它模型或账号；服务端模型列表也会过滤已弃用及默认未启用的 alpha 模型。
这属于运行时逻辑，更新服务端下发的运行时包即可，不需要重建沙箱镜像。

OpenCode 官方将 `--refresh` 用于更新缓存目录，并建议用 `opencode models` 核对完整的 `provider/model` ID：
参见 [CLI 文档](https://dev.opencode.ai/docs/cli#models) 与 [模型不可用排障](https://dev.opencode.ai/docs/troubleshooting/#model-not-available)。

### 项目共享沙箱

同一项目下的多个会话共享一个沙箱。会话使用各自的 Agent 配置、聊天进程和工具授权。工作目录由所选工作区决定。同一目录中的文件变更对其他会话可见。需要独立开发时，可创建新的 Git 工作树。

## 目录结构

```
sandbox/
├── Dockerfile / .dockerignore / docker-compose.yml   # 镜像构建（只含环境 + grasp-bootstrap.sh）
├── IMAGE_LEVEL         # 镜像能力版本号，写入 /etc/grasp-image-level；运行时包 MANIFEST 的 min_image
├── go.mod / go.sum / .gitignore                       # ACP 桥接服务（module: backend）
├── cmd/backend/        # 服务入口
├── internal/           # acp(ACP 协议传输层) + backend(...) + service/handler/router/...
├── web/                # 前端静态资源（进运行时包）
├── scripts/            # grasp-bootstrap.sh（打进镜像）；startup.sh / services.sh / memory-cap.sh / vnc-preview.sh / claude-env.sh（进运行时包）
├── docs/               # PROTOCOL.md / ARCHITECTURE.md / BACKEND.md
└── README.md           # 本文（镜像总览）
```

## 服务连接

Gateway 将资源池和分配信息传给沙箱。Runner 通过认证 WebSocket 连接本池 Gateway，按服务名称接收请求。会话和 IDE 使用 Unix 套接字，SSH 按连接启动，桌面和浏览器组件只在本机监听。无需给容器发布端口。

## Playwright + noVNC 预览

- 镜像预装 **Playwright Chromium**（`PLAYWRIGHT_BROWSERS_PATH=/ms-playwright`，版本 `1.61.1`）及系统依赖与 CJK 字体，`npx playwright test` / 无头浏览器验收开箱即用；项目 pin 其它版本时 `npx playwright install chromium` 会按需再拉。
- 沙箱**始终**启动 **headed Chromium on Xvfb + x11vnc + websockify** 预览栈：箱内 CDP `9222`、noVNC `6080`（无应用层鉴权，**不** publish 到宿主/LB），与直连预览共存。用户经 Grasp `/sandbox-vnc/:id/ws` 看这块屏幕（Auth 开启时须 Session），每个沙箱只有这一个地址；MCP 配置里的 chrome-devtools 条目操作的也是这个浏览器。镜像缺预览组件时只记录原因，backend 照常启动。桌面镜像（存在 `/etc/grasp-desktop`）在同一屏幕上另起桌面壳，见[桌面镜像](#桌面镜像可选)。

## 浏览器 MCP

沙箱内 headed Chromium 经 CDP 暴露成 **MCP 工具**（导航 / 点击 / 输入 / 截图 / 读 DOM / 看 console 等），只经 MCP 配置启用，没有环境变量开关：

- 新工作区的共享 Agent 默认带 `chrome-devtools` 条目（`command: chrome-devtools-mcp`，`args: ["--browser-url=http://127.0.0.1:9222"]`），所有 Agent 继承；单个 Agent 可同名覆盖或在 MCP 页签删除。
- 平台把合并后的 MCP 列表写进 `$CONFIG_ROOT/mcp.json`（以及 OpenCode 的 `opencode.json`、Codex 的 `config.toml`）；`startup.sh` 不改写这些文件。
- 镜像预装 **`chrome-devtools-mcp@1.14.0`**，通过 `--browser-url` 接入预览栈中的 Chromium。用户可在 noVNC 中看到 Agent 操作的浏览器。
- 平台为内置浏览器和本机 Blender MCP 接入 `grasp-desktop browser-mcp` 标准输入输出代理。项目会话默认在各自的后台标签页工作，共享登录状态。主动切到前台时，与桌面键鼠共用操作权。此时其他会话仍能查看各自的页面，可能弹出窗口的操作会收到占用提示。Blender 同一实例按调用互斥。用户接管和交还规则见[桌面控制协议](docs/PROTOCOL.md)。
- 网页上传时，Agent 在当前标签页用 `take_snapshot` 定位文件输入框或打开文件选择器的按钮，用 `upload_file` 选择沙箱内可读的聊天附件或工作区文件，再按页面流程提交并确认结果。操作用户的直连预览页时，由用户选文件，Agent 读取最新页面状态后继续。
- 存量工作区升级后不会自动获得该条目：在共享 Agent 的 MCP 页签点「快捷添加 → 浏览器」。

## 桌面镜像（可选）

`Dockerfile.desktop` 以默认镜像为基础，叠加 Openbox + xcompmgr + Plank + fcitx5 桌面壳、中文字体与一组 GUI 应用，并写入标记文件 `/etc/grasp-desktop`。`IMAGE_LEVEL`、bootstrap 与默认镜像均不变；运行时包同时支持两种镜像。

- `vnc-preview.sh` 检测到标记后调用 `desktop-session.sh` 起桌面壳（Grasp 壁纸、半透明底部 Dock、启动台 launcher），失败时记录原因到 `/run/grasp-desktop/state` 并回落 browser 模式。
- 启动台是 Chromium 的新标签页：运行时包里的 `share/desktop/newtab` 扩展用 iframe 嵌入 `127.0.0.1:6091`，地址栏保持空白。Dock 图标、启动台里浏览器 / 终端 / 文件的图标和 Dock 主题来自 `share/desktop/{icons,plank}`；其余应用用镜像构建时复制的图标（浏览器显示不了的 XPM 会被跳过）。
- `grasp-desktop` 随运行时包分发（`/opt/grasp-runtime/current/bin/grasp-desktop`）：`launcher` 子命令在 `127.0.0.1:6091` 提供启动台页面与 `POST /launch`（应用白名单 + Origin 校验）；`mcp` 子命令是 desktop MCP（截图、列出窗口与应用、移动鼠标、点击、拖拽、输入、按键、等待、滚动、聚焦窗口、启动应用）。
- `screenshot` 可传入 `region`（`x`、`y`、`width`、`height`）截取整屏的一部分，键鼠始终用整屏像素坐标。`move` 可触发悬停，遵守接管互锁。`wait` 可等待 1 到 5000 毫秒，支持 MCP 取消通知。
- 桌面 MCP 与 Blender MCP 不会自动注册：在 MCP 页签「快捷添加 → 桌面控制 / Blender」。Blender 官方 MCP 插件监听 `127.0.0.1:6092`。
- 软互锁：用户在 Grasp 接管画面时，平台经 `PUT /api/desktop/control` 上报 `holder=user`（每 10 秒续期，30 秒未续自动回到 `agent`）；此期间 desktop MCP 的键鼠类工具返回「用户正在控制」，桌面截图和窗口列表照常可用。内置浏览器和 Blender 代理也暂停接受新的操作。
- 选用：Docker / K8s 把沙箱镜像换成桌面镜像 tag（`ghcr.io/cocofhu/universal-sandbox:<版本>-desktop`，滚动 tag `desktop`）；E2B 见 `sandbox-gateway/deploy/e2b/README.md`。建议规格 ≥ 4 vCPU / 8 GiB 内存 / 30 GiB 磁盘。

## 快速运行

在仓库根目录运行 `./start.sh dev`，通过 Grasp 新建项目和会话，从沙箱控制台打开终端、IDE 或桌面。机器连接、运行包与密钥配置见 [Gateway 部署](../GATEWAY.md)。

## 多仓库 PULL

- 平级布局，每个仓库 clone 到 `/root/source/<name>/`：

```bash
-e GIT_REPOS="api|https://github.com/owner/api.git|main,web|https://github.com/owner/web.git"
```

  每项 `name|url|branch`；`branch` 可省；`name` 省略时从 URL 末段推导。已克隆仓库清单
  （`name` + `path`）汇总到 `/root/.sandbox/repos.json`，供业务方/工具发现。

## 手动压缩会话

`/compact` 仅在用户主动发送时执行。Codex app-server、OpenCode serve、Claude Code 和 CodeBuddy 的 stream-json 后端，以及提供 `summarize` 的本地 Cursor SDK 可以处理原生压缩。工具可能调用模型并产生费用。管理员可用下表中的开关按工具关闭此功能。

平台会话按握手声明的能力和原生会话代次派发，运行包不支持时在下一轮使用平台历史摘录。沙箱控制台在本地使用工具能力和控制台记录，无法原生压缩时立即重开会话并准备摘录。已派发但结果丢失时不会自动重试。平台可通过原操作的回放和回执恢复交付。

## 环境变量

所有配置都通过环境变量注入，均可选（留空则用默认值 / 跳过对应功能）。按用途分组：

### 1. 基础运行

| 变量 | 默认值 | 作用 |
| --- | --- | --- |
| `ROOT_PASSWORD` | `toor` | root 账户密码，同时作为 code-server 与 SSH 登录密码 |
| `WORKSPACE_DIR` | `/root/workspace` | 任务目录。原仓库放在同级的 `source` 目录。会话中的 IDE 打开该会话的工作目录 |
| `GRASP_DISABLE_NATIVE_COMPACTION` | 空 | 运行时进程读取。用逗号分隔 `codex`、`opencode`、`claude_code`、`codebuddy`、`cursor`，或设为 `*` 全部关闭。变更后重启对应的运行时进程。 |
| `GRASP_RUNNER_TMPFS_WORKSPACE` | 空 | 仅由容器启动器设置。确认工作区使用独立 tmpfs 时传入工作区的绝对路径，不能确认时留空。项目配置不能覆盖网关的判断。 |
| `SSH_KEY` | 空 | 一行 SSH 公钥，追加到 `~/.ssh/authorized_keys` 以免密登录（不设则用密码登录） |

### 2. 容器内 Docker（DinD）

| 变量 | 默认值 | 作用 |
| --- | --- | --- |
| `SKIP_INNER_DOCKER` | 空 | `1` 时不在容器内启动 `dockerd`（不需要嵌套 Docker 时用，省资源） |
| `INNER_DOCKER_STORAGE_DRIVER` | `vfs` | 容器内 dockerd 的存储驱动；`vfs` 兼容性最好，无特殊需求勿改 |
| `DOCKER_INSECURE_REGISTRIES` | 空 | 逗号分隔的 `host:port` 列表，写入 `daemon.json` 的 `insecure-registries`（拉私有 HTTP 仓库用） |

> 启用 DinD 需以 `--privileged` 运行容器。

### 3. 代码拉取（clone 前自动配置凭据）

| 变量 | 默认值 | 作用 |
| --- | --- | --- |
| `GIT_REPOS` | 空 | 多仓，逗号分隔，每项 `name\|url\|branch`（`branch`/`name` 可省）；各 clone 到 `/root/source/<name>/` |
| `GIT_REPO_AUTHORS` | 空 | 逐仓提交作者，JSON 数组 `[{"name","userName","userEmail"}]`，`name` 为克隆目录名；clone 后写入该仓库的 `git config user.*` |

### 4. Git 凭据与用户信息

已配置的 `GITHUB_TOKEN` / `GITLAB_TOKEN` 都会注入（`~/.git-credentials` + `gh` / `glab` 登录），不依赖当前 clone 仓库属于哪个平台。HTTPS clone 与 SSH 仍按仓库 URL 的 scheme 互斥选择。

| 变量 | 默认值 | 作用 |
| --- | --- | --- |
| `GITHUB_TOKEN` | 空 | GitHub token（`github.com` 或由 `GITHUB_URL` 匹配的自建实例）；已配置则自动 `gh auth login` |
| `GITHUB_URL` | 空 | 自建 GitHub 的 `scheme+host`，用于匹配 repo host |
| `GITLAB_TOKEN` | 空 | GitLab token；已配置则自动 `glab auth login` |
| `GITLAB_URL` | 空 | GitLab 实例地址（自建建议显式配置；空则默认 `gitlab.com`。不会把 GitHub / `GITHUB_URL` host 当成 GitLab） |
| `GIT_SSH_PRIVATE_KEY` | 空 | SSH 私钥内容，写入 `~/.ssh/id_rsa`（SSH clone 用），仅单独运行镜像时使用。经平台运行时 Git 凭据只来自仓库绑定的 Git catalog，不走 env |
| `GIT_SSH_KNOWN_HOSTS` | 空 | SSH known_hosts 内容（SSH clone 时必填，禁用 accept-new 兜底），仅单独运行镜像时使用 |
| `GIT_USER_NAME` | `sandbox` | 全局 `git config user.name` |
| `GIT_USER_EMAIL` | `sandbox@localhost` | 全局 `git config user.email` |

### 5. backend（ACP 桥接）/ agent

| 变量 | 默认值 | 作用 |
| --- | --- | --- |
| `AGENT_PROVIDER` | `cursor` | agent 后端，单活：`cursor` / `claude_code` / `codebuddy` / `trae` / `opencode` / `codex` / `deepseek_harness` |
| `ACP_BRIDGE_PASSWORD` | 空 | backend 登录口令（`POST /api/login` 下发 `agentchat_session` cookie）。Grasp 创建的沙箱总会设置；留空仅用于本地脚本调试 |
| `ACP_BRIDGE_MODEL` | 空 | 默认 agent 模型（不设则用后端默认）；AgentChat 各 Tab 可另选 |
| `ACP_BRIDGE_REASONING_EFFORT` | 空 | 仅 `codex`：思考强度，透传为 `-c model_reasoning_effort=<值>`（`minimal` / `low` / `medium` / `high`，视模型而定）；空或 `auto` 用 codex 默认 |
| `SANDBOX_CHAT_IDLE_TIMEOUT` | `10m` | 项目沙箱按会话回收空闲 Worker，使用 Go 时长（如 `15m`，至少 `1s`）。无效值回退至默认值。项目内不设固定会话数量上限 |
| `SANDBOX_MAX_CHATS` | `8` | 仅独立运行的 AgentChat 控制台使用的 Tab 上限，含 `default` |
| `CONFIG_ROOT` | 随后端 | 能力发现的配置树根，默认按后端取 `/root/.cursor` `/.claude` `/.codebuddy` `/.trae` `/.config/opencode` `/.codex` `/.dsh`；DeepSeek Harness 同步映射为 `DSH_HOME` |

### 6. 后端鉴权（通用别名，归一化到各 CLI 原生变量）

设 `ACP_*` 别名即可，backend 会在拉起后端子进程时映射为其真正读取的原生变量：

| 变量 | 归一化目标 | 作用 |
| --- | --- | --- |
| `ACP_CURSOR_API_KEY` | `CURSOR_API_KEY` | Cursor 后端鉴权 |
| `ACP_CLAUDE_API_KEY` | `ANTHROPIC_API_KEY` | Claude Code 后端鉴权 |
| `ACP_CODEBUDDY_API_KEY` | `CODEBUDDY_API_KEY` | CodeBuddy 后端鉴权 |
| `ACP_TRAE_API_KEY` | `TRAECLI_PERSONAL_ACCESS_TOKEN` | Trae 后端鉴权 |
| `ACP_TRAE_REGION` | `TRAECLI_HOST` | Trae 区域：`intl` → `https://www.trae.ai`；`cn` 用默认 |
| `ACP_DEEPSEEK_API_KEY` / `ACP_DEEPSEEK_HARNESS_API_KEY` / `GRASP_DEEPSEEK_API_KEY` | `DEEPSEEK_API_KEY` | DeepSeek Harness API Key |

> 也可直接注入各 CLI 原生变量（`CURSOR_API_KEY` / `ANTHROPIC_API_KEY` / `CODEBUDDY_API_KEY` 等）；`ACP_*` 仅为跨后端统一命名的便捷别名。
>
> Codex 不走这张别名表。登录态是 `CODEX_HOME`（默认 `/root/.codex`）下的 `auth.json`，不会把 `OPENAI_API_KEY` 归一化成 Codex 鉴权。

DeepSeek Harness 默认使用 `deepseek-flash`，`ACP_BRIDGE_MODEL` 可选 `deepseek-v4-pro`。模型从 ACP 返回的选项中匹配并通过 `session/set_config_option` 应用；未知模型在开始对话前报错。stdio MCP 命令在沙箱内解析成绝对路径，HTTP MCP 保留 URL 与鉴权 Header。

dsh 的启动 patch 不包含密钥，并关闭托管凭据来源，保证本次注入的环境凭据生效。平台配置生成器把角色与 alwaysApply 规则合成全局 `AGENTS.md`，skills 由 `$DSH_HOME/skills` 原生发现。ACP 本身只回 `stopReason`，计费用量由 bridge 读取 dsh 的 `storages/session_projcache` 投影并按轮差分，缓存缺失或回退时省略；子代理会话暂不汇总。bridge 重启后的自动恢复沿用现有 ACP 限制。镜像能力版本 2 增加 dsh；发布顺序为 server → 新沙箱镜像。

### 7. Claude Code 环境（`claude_code` 后端 / `ai-code` 便捷命令）

| 变量 | 默认值 | 作用 |
| --- | --- | --- |
| `ANTHROPIC_BASE_URL` | 空（用官方） | Claude/Anthropic 兼容端点（对接自建/代理模型时设） |
| `ANTHROPIC_AUTH_TOKEN` | 空 | 上述端点的鉴权 token |
| `CLAUDE_MODEL` | 空（用 claude 默认） | `ai-code` 封装命令使用的模型名 |
| `IS_SANDBOX` | `1` | 标记沙箱环境 |
| `API_TIMEOUT_MS` | `6000000` | Claude 请求超时（毫秒） |

### 8. 预览栈

| 变量 | 默认值 | 作用 |
| --- | --- | --- |
| `CDP_PORT` | `9222` | 箱内 Chromium CDP 监听端口（浏览器 MCP attach 目标；仅本机回环可达，不对外发布） |
| `WS_PORT` | `6080` | 箱内 noVNC websockify 端口（仅本机回环可达；用户走平台 VNC WS） |
| `VNC_PID_DIR` | `/tmp/sandbox-vnc` | 预览栈各进程 PID / 锁文件目录 |

### 8.1 E2B 客户机缓存上限

E2B 沙箱是 Firecracker 虚拟机，主机按客户机碰过的每一页计占用，客户机的页面缓存在主机上和进程内存一样占着。`services.sh` 管理的 `memory-cap`（`scripts/memory-cap.sh`）只在 `E2B_SANDBOX=true` 时运行：每 5 秒用 `memory.reclaim` 把文件缓存压回上限（先回收最冷的页，不动进程内存），新增的碎片空闲内存超过阈值时整理内存，让空闲页上报能把整块内存还给主机。Docker / K8s 沙箱跳过。客户机以 systemd 为 PID 1 时，它作为临时单元 `grasp-memory-cap` 运行（`Restart=always`、`OOMScoreAdjust=-1000`），被杀后 5 秒内自动拉起；没有 systemd 时退回 `setsid` 后台进程。

| 变量 | 默认值 | 作用 |
| --- | --- | --- |
| `GRASP_MEMORY_CAP_MIB` | `512` | 文件缓存上限（MiB），`0` 关闭 |
| `GRASP_MEMORY_CAP_INTERVAL` | `5` | 检查间隔（秒） |
| `GRASP_MEMORY_CAP_FRAG_MIB` | `512` | 距上次整理新增的碎片空闲内存超过此值才整理（MiB） |
| `GRASP_MEMORY_CAP_COMPACT_EVERY` | `60` | 两次整理的最短间隔（秒） |

### 9. 契约注入（启动期，先于所有服务）

| 变量 | 默认值 | 作用 |
| --- | --- | --- |
| `SANDBOX_INJECT_HEADERS` | **必填** | 只含当前批次的 Bearer 头，进入 Runtime 前清除 |
| `GRASP_RUNTIME_URL` | **必填** | 本池 Gateway 引导清单地址，包含实例和清单 SHA-256 |

## 契约注入

镜像级别 5 使用独立的启动入口。启动器只向清单同源的 Gateway 请求各包，不跟随重定向。首次创建和冷恢复先临时存放 Git、可选配置和运行包，验证全部文件与运行版本后才安装配置并切换 `current`。失败时不执行启动脚本。普通启动优先使用已验证的本地运行包。`/root/.sandbox/init.d/*.sh` 钩子在安装完成后按文件名顺序执行。

## 协议

backend（ACP 桥接）对外协议（`/api/capabilities`、会话 `/ws`、`/api/events` 等）见 [PROTOCOL.md](./docs/PROTOCOL.md)。

> 「本次会话产生了什么代码变化」不由沙箱提供：业务方在需要时经 `docker exec` / `kubectl exec` 进沙箱用 git 命令自取。

## 资源管理

Gateway 使用所选驱动创建和管理沙箱。镜像提供环境，Runtime 负责会话、IDE、桌面和项目文件操作。
