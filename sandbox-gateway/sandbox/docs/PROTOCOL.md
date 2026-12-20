# 项目沙箱协议（WSP/1）

同一项目的所有会话共用一个沙箱。处于同一工作区的助手会直接看到彼此写入的文件，包括尚未提交的改动。
不同工作区可以用 Git 工作树分别检出代码。授权的 `workspace_create` 只准备工作区。授权的 `agent_handoff` 会在工作区就绪后立即启动独立会话，只发送明确提供的简短任务说明，不回传执行结果。

每个会话使用独立的 CLI 进程、原生会话、配置目录和 MCP 授权。多个进程仍共享文件系统、网络与系统用户，
因此这个隔离用于防止串话和误用配置。不同用户需要独立沙箱。

## 0. 传输与端点

- 沙箱在容器内监听一个 HTTP/WebSocket 端口(参考实现:`8765`,可由 `ACP_BRIDGE_PORT` 覆盖)。
- Grasp 服务端经沙箱的会话端点访问后端。浏览器使用平台鉴权的会话接口。
- 所有 `/api/*` 端点与 `/ws` 同源同端口。
- 鉴权:口令只从 `ACP_BRIDGE_PASSWORD` 读取。Grasp 创建的沙箱**总会**设置该口令,并且
  拒绝在口令为空时连接:先 `POST /api/login {"password"}`,从响应取 `agentchat_session`
  cookie,再带该 cookie 访问 `/ws` 与 `/api/*`。项目模式还校验请求签名，见第 3 节。

协议表面:

| 能力 | 端点 / 端口 | 说明 |
| --- | --- | --- |
| 能力发现 | `GET /api/capabilities?chat=<id>` | 绑定后返回对应助手的能力描述符 |
| 会话 | `GET /ws?chat=<id>` + `GET /api/events?chat=<id>` | Agent 交互通道(对话 + 流式事件 + 历史) |
| IDE(可选) | code-server 端口 | 浏览器内编辑器,纯参考实现 |
| 预览桌面(可选) | CDP `:9222` + websockify `:6080` | 沙箱内 headed 浏览器;见 §5 |
| 运行时忙闲(参考实现) | `GET /api/runtime/busy` | 仅回环来源、不走登录鉴权;`{"busy","reason"}`,供热更新判断能否重启 backend;见 §4.2 |

---

## 1. 能力发现(握手)

`GET /api/capabilities?chat=<id>` → 能力描述符。客户端据此判断当前会话能否
上报用量,并对缺失能力**安全降级**。

```json
{
  "protocol": "wsp/1",
  "agent":   { "runtime": "cursor-sdk", "name": "...", "version": "..." },
  "session": { "ws": "/ws", "events": "/api/events", "tokenUsage": true, "steer": true, "resume": true },
  "ide":     { "codeServer": true, "port": 8744 },
  "preview": {
    "vnc": true,
    "cdpPort": 9222,
    "websockifyPort": 6080
  },
  "desktop": {
    "available": true,
    "statusPath": "/api/desktop/status",
    "controlPath": "/api/desktop/control"
  },
  "config": {
    "mcp":    { "path": "<configRoot>/mcp.json", "schema": "mcpServers" },
    "rules":  { "dir": "<configRoot>/rules" },
    "skills": { "dir": "<configRoot>/skills" },
    "env":    { "via": "container-env" }
  }
}
```

- `protocol`:协议版本。客户端对未知大版本仅告警、不阻断(向前兼容)。
- `session.steer`:运行中的一轮能否直接接收追加消息(`op:steer`);为 `false` 时平台中断当前轮,再把消息作为下一轮发送。
- `session.resume`:重启 Agent 进程(换模型、进程意外退出、休眠恢复后重建)后能否接回同一原生会话。
  接不回时,下一轮 `prompt_done` 带 `sessionReset: true`,平台向用户显示重置状态，不能自动重发历史。
- `session.tokenUsage`:会话事件/连接负载是否携带用量(token)字段。参考实现按所选 Agent
  据实填写:原生协议能给出用量的(如 `cursor`)为 `true`,并在事件里透出 `usage`;给不出的为 `false`。
- `preview` 缺省 / `preview.vnc=false` → 沙箱不提供预览桌面,平台对应用预览
  的 noVNC Tab 应降级(不可用或提示镜像不支持)。见 §5。
- `desktop.available`:镜像是否为桌面变体(存在 `/etc/grasp-desktop`)。见 §5.6。
- `config.*`:**配置注入契约**,见 §4。

---

## 2. 环境能力

沙箱提供一个可开发/可运行命令的工作区。

- 入参语义:**工作区来源** + **环境变量**。
  - core 语义:`WORKSPACE_DIR`(工作目录),容器进程 cwd 即此目录。
  - 参考实现:`GIT_REPOS`(逗号分隔,每项 `name|url|branch`)触发逐仓 git clone 到
    `WORKSPACE_DIR/<name>/`(根目录不是仓库);`GITLAB_URL`/`GITLAB_TOKEN` 供 glab,
    `GITHUB_URL`/`GITHUB_TOKEN` 供 gh。
    这些都是 reference-only —— 换其它来源/VCS,改对应实现即可。
  - Grasp 平台按仓库登记生成 `GIT_REPOS` 与 `GIT_REPO_AUTHORS`(逐仓提交作者 JSON):
    项目绑定仓库，创建工作区时选择各仓库的提交起点;每个仓库的访问凭据和提交身份
    在仓库登记里配置。Agent 环境变量不能设置这两个键;没有绑定仓库即不 clone。
- 终端和工作区命令由平台通过沙箱 SSH 端点执行。

---

## 3. 会话能力

平台以 `GRASP_PROJECT_RUNTIME=1` 启动项目沙箱。就绪探针 `/ws?probe=ready` 只做握手，空项目也能正常就绪。

1. 平台通过 `PUT /api/chat-bindings/:id` 准备 CLI。请求中包含 `cwd`、`env`、`files` 和工具配置指纹 `toolFingerprint`。工作目录必须位于项目根目录下。配置相同会复用当前进程，授权变化会替换空闲进程。执行中的进程会拒绝替换。
2. 成功返回 `204` 和 `X-Grasp-Generation`。连接 `/ws?chat=<id>` 时携带这个值。旧连接不能附着到新进程。事件、队列、模型与能力查询也必须指定 `chat`，不存在的会话直接报错。
3. `DELETE /api/chat-bindings/:id` 释放对应进程。重复释放安全，其他会话和共享文件保持不变。助手原生记录留在该会话自己的目录，供重新连接。

平台使用沙箱口令作为 HMAC-SHA256 密钥。签名原文依次为 `grasp-chat-v1`、HTTP 方法、包含查询串的 URI、进程代号，各行以换行结束，最后附上请求体原始字节。十六进制签名放在 `X-Grasp-Chat` 头中。

WebSocket 使用 JSON 帧。用户发送的正文保持原样，浏览器工具不会附加平台说明。附件引用只来自本次选择，压缩命令只处理当前会话。

- `→ {op:"connect", connectId?, cwd?, fsRoot?, mcpServers?, autoPermission?}`
- `← {op:"connected", connectId, sessionId, resumed, eventLog, totalTurns, hasMoreTurns, agent:{name,version}, ...}` ——
  `resumed` 为真表示这个 Agent 接回了原生会话（如后端重启后接回上次的对话），对话上下文仍在 Agent 内。
  `connectId` 原样带回所应答的 `connect`；新连接收到的当前状态和其它请求触发的广播（如换模型）为空串，等待握手的客户端只认自己的 `connectId`。
- `→ {op:"chat", content, images?, opId?, deadlineSec?}` → 流式
  `← {op:"event", opId?, data:{type:"session_update"|...}}`,以轮次边界事件收尾(见下)。
  `opId` 由客户端生成;沙箱在该轮的**每一帧** `event`(含 `prompt_begin`/`prompt_done`)
  以及该轮的 `error` 上原样带回,客户端据此只认本轮的帧、忽略其它轮次的残留帧。
  Grasp 每轮都带 `opId`,并丢弃没有 `opId` 的 `event` 帧。
  `deadlineSec` 可选,覆盖本轮的总时长上限;`idleSec` 可选,覆盖本轮的无动作时限(见 3.3)。
- `← {op:"queue_state", busy, queue_length, queue_capacity, queue_entries, running?}` ——
  每次入队/出队以及**轮次开始/结束时**广播;`busy` 是**权威的会话忙/闲信号**
  (`true` 表示一次 `session/prompt` 正在处理中,`false` 表示当前空闲)。
- `→ {op:"cancel", opId?}` 取消。不带 `opId`:取消当前轮并清空排队。带 `opId`:
  只取消该轮——正在运行则中断它,仍在排队则移出队列。沙箱回
  `← {op:"cancel_ack", opId, status}`,`status` 为 `cancelling`(运行中,随后以该轮
  `prompt_done{stopReason:"cancelled"}` 收尾)、`removed`(已从队列移除)或
  `unknown`(该轮已不存在),之后广播一次 `queue_state`。
- `← {op:"liveness", opId, data:{active, cpuMs, ioBytes, idleSec, limitSec, lastTool?}}` ——
  一轮运行期间约每 60s 一次的心跳:`active` 表示上次心跳以来 Agent 有没有活动(输出事件、
  进程树 CPU 或 IO),`cpuMs`/`ioBytes` 是这段时间的用量,`idleSec` 是已连续无活动的秒数,
  `limitSec` 是本轮无动作时限。客户端收到过心跳后,可以把「长时间收不到任何帧」直接判定为沙箱失联。
- `← {op:"error", message, agentExited?}`。
- 历史回放:`GET /api/events?chat=<id>&before=<turn>&limit=<n>` → `{events, hasMore}`。
- 可选 `usage`:能力声明 `session.tokenUsage=true` 时,事件/连接负载携带用量字段。

事件记录按会话读取。

### 3.1 轮次边界与忙/闲推导

一轮 `chat` 的事件流由一对边界事件包裹:

- `← {op:"event", data:{type:"prompt_begin"}}` —— 本轮开始(可选;`busy` 随之翻为 `true`)。
- `← {op:"event", data:{type:"prompt_done", stopReason}}` —— 本轮结束;`stopReason`
  取值如 `end_turn` / `cancelled` / `timeout`(超过本轮总时长)/ `stuck`(Agent 被判定卡住)/ `max_tokens` 等。

客户端可由 `queue_state.busy`(权威),或等价地由 `prompt_begin`/`prompt_done`
这对边界,推导「运行中 / 空闲中」用于展示。注意:一轮长时间的工具调用期间**没有事件帧**
但 `busy` 仍为 `true`,因此忙/闲必须以 `busy`(或轮次边界)为准,**不能**用「多久没有事件」
去猜,否则会把静默的长工具调用误判为空闲。

### 3.2 完成判定(协议信号)

客户端以当前 `opId` 的 `prompt_done` 为本轮结束信号。其他会话和已过期轮次的事件不参与判定。

### 3.3 超时语义(客户端策略,reference-only 默认值)

**沙箱侧看门狗(权威)**:沙箱对每一轮设两道上限。

- **无动作**:每 30s 采样一次 Agent 进程树(CLI 进程及其子进程;前台有 `docker` 客户端时连同
  dockerd 和容器进程)的 CPU 与 IO。一个采样周期内 CPU ≥ 0.3s 或 IO ≥ 4KiB,或收到任何事件帧,
  都算有活动。所以跑构建、跑测试、等模型长时间思考的 Agent 不会被误判。读不到 `/proc` 时只看事件帧。
  CLI 只在等自己起的后台任务时(见下方 `SANDBOX_BG_TASK_GRACE`),它的 CPU / IO 不算活动。
- **原地打转**:连续 16 次参数完全相同的工具调用。

项目中的会话遇到空闲超时或反复调用时，向用户报告错误，并以 `prompt_done{stopReason:"stuck"}` 结束。平台不会自动附加续跑提示。独立运行的沙箱可以在首次停滞时续跑一次。总时长到点则直接以 `prompt_done{stopReason:"timeout"}` 收尾。

- `SANDBOX_TURN_IDLE_TIMEOUT`(默认 `20m`,可被 `chat.idleSec` 按轮覆盖):连续这么久没有任何活动;
- `SANDBOX_TURN_MAX_DURATION`(默认 `0` 不限,可被 `chat.deadlineSec` 按轮覆盖):整轮总时长,到点直接超时。
- `SANDBOX_AGENT_MAX_AGE`(默认 `6h`):长驻 Agent 进程服务一个会话的最长时间,到点后在下一轮开始前重建并接回原会话;`0` 不限。
- `SANDBOX_LIVENESS_CPU_MS`(默认 `300`)/ `SANDBOX_LIVENESS_IO_BYTES`(默认 `4096`):一个采样周期内算作有活动的 CPU / IO 阈值。
- `SANDBOX_BG_TASK_GRACE`(默认 `2m`):one-shot CLI 要等它起的所有后台 shell 结束才给出结果、退出,
  Agent 用后台任务起的常驻服务会让这一轮一直不结束。没有前台工具在跑、只剩后台 shell、输出也安静了这么久,
  沙箱就结束这些后台 shell 的进程组(先 SIGTERM,1s 后 SIGKILL),CLI 随后自行收尾。只处理能确认属于本轮
  CLI 的进程(CLI 的后代、自成进程组、启动时间未变)。另外,CLI 给出结果后 5s 仍不退出,按本轮正常结束并杀掉
  它的进程组。claude `-p` 自己也会等后台 shell(默认最多 10 分钟,到点杀掉再退出),沙箱用同一个值设置
  `CLAUDE_CODE_PRINT_BG_WAIT_CEILING_MS`(已显式设置时不覆盖)。

时长取值为 Go duration(如 `90s`)或纯秒数,`0` 关闭。

以下超时是**客户端策略**,作为沙箱看门狗之外的兜底:

- **沙箱失联**:参考实现每轮下发 `idleSec`(设置页「Agent 无动作时限」,默认 20 分钟)。
  收到过 `liveness` 心跳后,3 分钟收不到任何帧即判定沙箱失联;对不发心跳的旧沙箱,
  窗口为 `2×idleSec` 再加最多 2 分钟,让沙箱先续跑、再自己停下。客户端放弃时须发
  `cancel{opId}` 并等待确认(`cancel_ack` 或该轮 `prompt_done`),未确认则视为与沙箱失步、
  不得假定沙箱空闲。多会话共用沙箱，单个会话的连接错误不能触发整个沙箱的销毁。

- **连接握手超时**:`connect` 握手参考实现为 3 分钟,内含约 90s 的鉴权预热重连窗口
  (Agent 冷启动登录期间的瞬时 `Authentication required` 会自动重连)。

---

## 4. 配置作用域

项目沙箱启动时只准备代码、Git 凭据和公共运行环境。平台在每次绑定时使用当前助手的文件、工具授权和环境变量。
默认的 `/root/.grasp/chats/<id>` 是 CLI 的独立 HOME。配置、缓存与临时文件都在此目录下，CLI 的工作目录则指向选定工作区。未授权的工具不会从其他会话继承。

### 4.1 启动期注入接口(参考实现,先于所有服务)

除 bind-mount 外,参考实现在 `startup.sh` 里提供一个**服务启动前**的复制/解压注入接口,
供无法 bind-mount 的场景(如 K8s ConfigMap 挂到临时目录、`docker cp` 进容器后再就位)使用。
**它一定早于 backend / code-server / SSH / noVNC 起来**,因此这些服务启动时即可看到注入内容。

- 声明式 `SANDBOX_INJECT="src[|dest],src2[|dest2],…"`:
  - `src` 为容器内已存在的文件/目录/归档,或 `http(s)://` URL;
  - 归档(`.tar` `.tar.gz` `.tgz` `.tar.bz2` `.tar.xz` `.zip`)**解压**到 `dest`,其余**复制**到 `dest`;
  - `dest` 省略时默认 `$CONFIG_ROOT`(即 `configRoot`)。
- 钩子式 `/root/.sandbox/init.d/*.sh`:按文件名排序,在服务启动前依次 `source` 执行(任意自定义逻辑)。

**鉴权**:注入接口本身不是运行时 API、不单独鉴权——授权由「谁能拉起沙箱 / 挂载文件」隐式赋予
(设 env、bind-mount、`docker cp` 均是容器启动方的权限)。仅 `http(s)://` 远端需凭据时:首选
预签名 URL;或经 `SANDBOX_INJECT_HEADERS`(每行一个 HTTP 头)下发鉴权头(用 `curl -K` 配置文件,
不进 `ps` 参数,日志隐去 query)。本地文件/目录/归档无需鉴权。

### 4.2 运行时包(参考实现)

参考实现的镜像只含环境与启动器 `/grasp-bootstrap.sh`;`startup.sh`、`backend`
等逻辑打成运行时包(`scripts/build-sandbox-runtime.sh`),由平台下发:

- 启动:平台设 `GRASP_RUNTIME_URL`(鉴权头复用 `SANDBOX_INJECT_HEADERS`)。容器入口 `grasp-bootstrap.sh fetch`
  下载、校验(MANIFEST 的 `version` = 内容 sha256、`arch`、`min_image` ≤ `/etc/grasp-image-level`)后安装到
  `/opt/grasp-runtime/<version>`,切换 `current` 软链并 exec `current/scripts/startup.sh`。未设置时失败退出。
- Runtime 从环境中读取资源池、实例标识、专用凭据和 Server 地址，主动注册。Server 从具名流读取运行状态。

## 5. 预览桌面能力(可选,应用预览)

开启预览能力的助手需要在**同一沙箱网络命名空间**内打开应用页面,供人工复审(noVNC
画面 + CDP Pick/导航)。预览浏览器**必须跑在沙箱本体内**,不得由平台在同网桥上
另起全局 Chromium 池(避免跨 sandbox 串扰与扁平网络可达)。

### 5.1 启用

- 预览栈**始终启动**,没有开关变量:参考实现 `startup.sh` 无条件后台执行
  `/usr/local/bin/vnc-preview.sh`;若沙箱已启动后预览栈退出,平台可
  `docker exec … /usr/local/bin/vnc-preview.sh` 幂等拉起(脚本探测 CDP 已就绪则直接退出 0)。
- 镜像缺少预览组件时脚本记录原因并退出,backend 照常启动。

> **经 MCP 暴露**:CDP(`:9222`)不仅供平台侧 Pick/导航,也可作为 **agent 的浏览器工具**。
> 平台在 MCP 配置中写入 `chrome-devtools` 条目(`chrome-devtools-mcp --browser-url=http://127.0.0.1:9222`),
> 按 §4 的配置注入契约生成 `configRoot/mcp.json`;沙箱脚本不改写该文件。agent 与人看到的是同一个浏览器。
> 写入时该命令经 `grasp-desktop browser-mcp` 代理启动,Agent 操作的标签页会被切到前台(用户接管桌面时除外)。

### 5.2 端口与可达性契约

沙箱在**容器网 / ClusterIP** 上监听 CDP/noVNC(平台侧 dial 容器 IP 或
`<svc>.<ns>.svc.cluster.local`,**不得** publish 到宿主机或外部 LoadBalancer)。
用户/不可信网络不可直连;无应用层鉴权(`socat` + `x11vnc -nopw`)。

| 端口 | 协议 | 用途 | 可达面 |
| --- | --- | --- | --- |
| `9222` | HTTP CDP (`/json/version` + DevTools) | Pick / navigate / 开隔离 tab | 仅集群内 / 容器网;Grasp 拨号 |
| `6080` | WebSocket(`grasp-desktop vnc-ws`:`/audio` 为桌面声音,其余路径 → RFB) | 前端 noVNC 画面与声音 | 仅集群内 / 容器网;用户经 Grasp WS |

用户只走平台代理:

- `/sandbox-vnc/:sandboxId/ws`（每个沙箱一个桌面；应用端口是桌面里的页面）
- `/sandbox-audio/:sandboxId/ws`（同一桌面的声音：s16le 交错立体声 48 kHz，每帧 20 ms；静音帧不发送）

启用平台 Auth 时这两个 WS **须有效 Session**（仅校验登录有效，不校验沙箱/跑步归属）。
集群外 Grasp 不能拨 CDP/noVNC,不是支持的拓扑。旧书签 `host:9222` /
`host:6080` 不可达为预期破坏性变更。Docker 已运行容器的 `-p` 须 TTL/Reinstall；
K8s 存量 `*-lb` 在网关启动调和 / Start / Reinstall 完成前仍可能对外暴露这两口。

参考实现细节(可替换,只要对**平台**契约不变;勿改 `vnc-preview.sh` 监听与 `-nopw`):

- Chromium remote-debugging 绑 loopback(如 `:9223`),再经 `socat` 转到 `0.0.0.0:9222`。
- `x11vnc` 只听 localhost RFB,`grasp-desktop vnc-ws` 把 `:6080` 转到该 RFB(运行时缺该二进制时回退 `websockify`)。
- 声音:`pulseaudio` 加载 null sink `grasp`(socket `/tmp/grasp-pulse/native`,经 `PULSE_SERVER` 给 Chromium 与桌面应用),`vnc-ws` 每个 `/audio` 连接用 `parec` 录 `grasp.monitor`。镜像无 `pulseaudio` 时桌面无声,`/audio` 返回 503。
- 建议 `--shm-size≥1g`,避免 Chromium `/dev/shm` 耗尽。
- 不做传统 VNC 8 字符密码;隔离靠发布面 + 平台 Session,不靠 RFB 鉴权。

### 5.3 导航目标(隔离)

平台经 CDP 让沙箱内 Chromium 打开的 URL 必须是:

```
http://127.0.0.1:<port>/
```

其中 `<port>` 为 Agent 经 `set_preview(port)` 注册的应用端口。流量不出沙箱网络命名空间。

对照:iframe `PreviewProxy` 仍反代容器网桥 IP(`http://<sandbox-ip>:<port>/`),应用进程
仍须监听 `0.0.0.0:<port>`(不能只绑 loopback),否则代理 502 —— 这与预览桌面的
loopback 导航是两条路径,互不替代。

### 预览页面

应用监听沙箱回环端口。Server 校验会话与预览登记，通过 Runtime 访问应用，在页面响应中加入元素选择脚本。独立预览域名由 Server 提供专属的脚本与抽屉票据入口。

### 5.4 生命周期

- 预览桌面随沙箱 Create/Destroy;销毁后 CDP/websockify 不可达,平台应断开预览 WS。
- 同一沙箱默认**一个 X 桌面**;多 viewer 共享同一显示(约定单人审批,或自行串行)。
- `capabilities.preview` 声明本镜像是否具备该能力及端口号;缺省视为不支持。

### 5.6 桌面变体(可选)

桌面镜像存在标记 `/etc/grasp-desktop`。预览脚本在同一 `DISPLAY` 上起桌面壳;失败时回落
browser 模式,并把原因写进 `/run/grasp-desktop/state`。

- 端口:`6090`–`6099` 为桌面内部服务保留段,**仅监听回环**(启动台 launcher `6091`、
  Blender MCP 插件 `6092`)。平台拒绝把该段登记为应用预览。
- `GET /api/desktop/status` → `{"mode":"desktop|browser","shellReady":bool,"agentActive":bool,
  "holder":"agent|user","expiresAt":"RFC3339|空","fallbackReason":"…","apps":["blender",…]}`。
  `agentActive` 表示 agent 回合是否在运行。
- `PUT /api/desktop/control`,body `{"holder":"user|agent","client":"<可选查看者 id>"}`:
  `user` 需每 10 秒续期,30 秒未续期自动回到 `agent`;多个查看者任一持有即 `user`,全部归还或
  过期才回到 `agent`。其它取值 → `400`。状态落在内存盘 `/run/grasp-desktop/control`。
- desktop MCP 在 `holder=user` 时拒绝点击、拖拽、输入、按键、滚动、聚焦窗口、启动应用,返回
  「用户正在控制」;截图与列表类工具照常可用。该检查只在每次工具调用开始时进行,已在执行中的
  调用(如长文本输入)不会被接管中断。平台只允许登录用户对自己可访问的沙箱调用
  control,公开分享票据不可调用。

---

## 6. 参考实现(reference-only)

| 协议能力 | 本目录参考实现 |
| --- | --- |
| 会话 | ACP agent 经 backend 桥接(ACP/JSON-RPC) |
| IDE | `code-server`(8744) |
| 预览桌面 | `vnc-preview.sh`(Xvfb + Chromium + x11vnc + websockify),始终启动;桌面镜像另起 `desktop-session.sh` |
| 运行时包 | `grasp-bootstrap.sh`(镜像)+ `scripts/build-sandbox-runtime.sh` 产物(平台下发);`services.sh` 管理常驻服务 |
| 鉴权密钥 | `CURSOR_API_KEY`、`GITLAB_TOKEN` 等仅参考实现需要 |
