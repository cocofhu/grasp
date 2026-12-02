# Workflow Sandbox Protocol (WSP/1)

本文件定义 **工作流与「沙箱」之间的抽象协议**。沙箱是一种**能力**,
不绑定任何特定工具:它为工作流提供「代码开发/测试环境 + Agent 会话」,
以及可选的「应用预览桌面」(headed Chromium + VNC,供应用预览人工复审)。
只要一个容器镜像满足本协议,无论内部用不用 Cursor、Git、GitLab,都能被工作流
当作沙箱驱动。

本目录的实现(`Dockerfile` + ACP 桥接服务(`cmd`/`internal`/`web`) + `vnc-preview.sh`)是一个**参考实现**:
用 ACP 兼容 agent 跑会话、用 code-server 当 IDE、用 Xvfb/Chromium/x11vnc/websockify
做预览桌面。这些都是 **reference-only**,可被替换。

> 「本次会话产生了什么代码变化」不属于本协议:由业务方在需要时经 `docker exec` /
> `kubectl exec` 进沙箱自行用 git/vcs 命令获取。

---

## 0. 传输与端点

- 沙箱在容器内监听一个 HTTP/WebSocket 端口(参考实现:`8765`,可由 `ACP_BRIDGE_PORT` 覆盖)。
- Grasp 通过沙箱的 session 端点访问;浏览器经 `/sandbox-bridge/:id/` 反向代理。
- 所有 `/api/*` 端点与 `/ws` 同源同端口。
- 鉴权:口令只从 `ACP_BRIDGE_PASSWORD` 读取。Grasp 创建的沙箱**总会**设置该口令,并且
  拒绝在口令为空时连接:先 `POST /api/login {"password"}`,从响应取 `agentchat_session`
  cookie,再带该 cookie 访问 `/ws` 与 `/api/*`。只认这一个 cookie 名。

协议表面:

| 能力 | 端点 / 端口 | 说明 |
| --- | --- | --- |
| 能力发现 | `GET /api/capabilities` | 握手:返回能力描述符,通信前先调用 |
| 会话 | `GET /ws` + `GET /api/events` | Agent 交互通道(对话 + 流式事件 + 历史) |
| IDE(可选) | code-server 端口 | 浏览器内编辑器,纯参考实现 |
| 预览桌面(可选) | CDP `:9222` + websockify `:6080` | 沙箱内 headed 浏览器;见 §5 |
| 运行时忙闲(参考实现) | `GET /api/runtime/busy` | 仅回环来源、不走登录鉴权;`{"busy","reason"}`,供热更新判断能否重启 backend;见 §4.2 |

---

## 1. 能力发现(握手)

`GET /api/capabilities` → 能力描述符。工作流据此决定走哪些路径、如何注入配置、能否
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
  接不回时,下一轮 `prompt_done` 带 `sessionReset: true`,平台据此补发对话记录。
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
    工作流在设置里绑定仓库,运行启动时快照所选仓库;每个仓库的访问凭据和提交身份
    在仓库登记里配置。Agent 环境变量不能设置这两个键;没有绑定仓库即不 clone。
- 终端/命令:由宿主 `docker exec` 进入容器执行(本镜像因此不内置 SSH 与 DinD)。

---

## 3. 会话能力

WebSocket `/ws`,JSON 帧。可选查询参数 `chat=<id>` 选择会话(由 `POST /api/chats` 创建),
缺省为 `default` 会话;工作流不带该参数即可,语义与单会话一致。`/api/events` 同样接受 `chat`。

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
- 历史回放:`GET /api/events?before=<turn>&limit=<n>` → `{events, hasMore}`。
- 可选 `usage`:能力声明 `session.tokenUsage=true` 时,事件/连接负载携带用量字段。

工作流既可呈现「原始事件日志」也可呈现「对话」两种视图。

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

客户端收到 `prompt_done` 即认为**本轮**结束(对应参考实现服务端 `dispatchEventData` 中
`ev.Type == "prompt_done"` 返回 done)。补充说明:框架类节点在协议轮次完成之外,还会做
**产物契约校验**(是否写出约定 artifact、计划是否全部完成),这是 code-flow 的上层策略,
**非协议要求**;校验不满足时可能对同一节点发起多轮 `chat`(即出现多个 `prompt_done`)。

### 3.3 超时语义(客户端策略,reference-only 默认值)

**沙箱侧看门狗(权威)**:沙箱对每一轮设两道上限。

- **无动作**:每 30s 采样一次 Agent 进程树(CLI 进程及其子进程;前台有 `docker` 客户端时连同
  dockerd 和容器进程)的 CPU 与 IO。一个采样周期内 CPU ≥ 0.3s 或 IO ≥ 4KiB,或收到任何事件帧,
  都算有活动。所以跑构建、跑测试、等模型长时间思考的 Agent 不会被误判。读不到 `/proc` 时只看事件帧。
  CLI 只在等自己起的后台任务时(见下方 `SANDBOX_BG_TASK_GRACE`),它的 CPU / IO 不算活动。
- **原地打转**:连续 16 次参数完全相同的工具调用。

无动作或打转第一次不结束用户这条消息:杀掉当前进程组,发 `turn_segment`,再用同一会话
`--resume` 续跑一次(续跑说明只给 Agent,不出现在用户气泡里)。再发生一次,才以 `error_text`
说明原因、再发 `prompt_done{stopReason:"stuck"}` 收尾。总时长到点则直接以
`prompt_done{stopReason:"timeout"}` 收尾。给用户看的说明不包含后台拉起命令。

- `SANDBOX_TURN_IDLE_TIMEOUT`(默认 `20m`,可被 `chat.idleSec` 按轮覆盖):连续这么久没有任何活动;
- `SANDBOX_TURN_MAX_DURATION`(默认 `0` 不限,可被 `chat.deadlineSec` 按轮覆盖):整轮总时长,到点直接超时;工作流节点通过 `deadlineSec` 传入节点时限,Solo 不传;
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
  不得假定沙箱空闲。该错误视为**可重试**(换新沙箱重试,默认最多 3 次)。
- **Agent 卡住**:`prompt_done{stopReason:"stuck"}` 视为错误,节点换新沙箱、带上原因重跑一次。
- **节点总时限**:参考实现不限单轮时长,只限一个节点所有 Agent 回合的总时间(画布节点的「超时」,
  空为平台兜底 24 小时),并据剩余时间下发 `deadlineSec`(多给 60s,让平台先报节点超时)。到点**不可重试**。
- **连接握手超时**:`connect` 握手参考实现为 3 分钟,内含约 90s 的鉴权预热重连窗口
  (Agent 冷启动登录期间的瞬时 `Authentication required` 会自动重连)。

---

## 4. 配置注入契约

`capabilities.config.*` 声明工作流应把 MCP / 规则 / 技能 / 环境变量注入到**哪里**:

- `mcp`:MCP 服务清单文件路径与 schema(参考:`/root/.cursor/mcp.json`,`mcpServers`)。
- `rules`:规则目录(参考:`/root/.cursor/rules`)。
- `skills`:技能目录(参考:`/root/.cursor/skills`)。
- `env`:环境变量注入方式(参考:`container-env`,即 `docker run -e`)。

参考布局为 `configRoot`(默认 `/root/.cursor`)整树 bind-mount 进容器。**注意**:config
挂载发生在容器 `docker run` 时,早于桥接进程起来提供 `/api/capabilities`;因此 `config.*`
是**协议层的静态约定**(供第三方实现与自省对齐),而非运行时可改写预启动挂载的开关。
实现可自定义这些路径,但需在 capabilities 中如实声明,并保证 `docker run` 时按该约定接受注入。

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

参考实现的镜像只含环境与启动器 `/grasp-bootstrap.sh`;`startup.sh`、`backend`、`preview-inject`
等逻辑打成运行时包(`scripts/build-sandbox-runtime.sh`),由平台下发:

- 启动:平台设 `GRASP_RUNTIME_URL`(鉴权头复用 `SANDBOX_INJECT_HEADERS`)。容器入口 `grasp-bootstrap.sh fetch`
  下载、校验(MANIFEST 的 `version` = 内容 sha256、`arch`、`min_image` ≤ `/etc/grasp-image-level`)后安装到
  `/opt/grasp-runtime/<version>`,切换 `current` 软链并 exec `current/scripts/startup.sh`。未设置时失败退出。
- 热更新:平台经 SSH 执行 `grasp-bootstrap.sh install-stdin`(包从 stdin 读),再执行
  `/opt/grasp-runtime/current/scripts/services.sh restart preview-inject` 与 `restart backend --if-idle`。
- 退出码契约:`grasp-bootstrap.sh` 0 成功 · 1 失败 · 2 用法错误 · 4 镜像版本不够(需重建镜像);
  `services.sh` 3 = backend 忙(有进行中的轮次、排队的 prompt 或已连接的 `/ws` 客户端),稍后重试。
- `GET /api/runtime/busy`:只接受回环来源,注册在登录鉴权之前;返回 `{"busy":bool,"reason":"turn:<chat>|queue:<chat>|clients:<chat>"}`。

### 按 Agent 配置的注入布局(参考实现)

参考实现把两个注入根做成**每个 Agent 可配置、随 Agent 持久化**的字段(存于
`agent.json` 的 `layout`),并在**创建沙箱时**按其挂载/设环境变量,而非写死:

- `configRoot`:Agent 工作目录(rules/、skills/、mcp.json)RW 挂载到容器内的路径(默认 `/root/.cursor`)。
- `workspaceDir`:仓库克隆与代码执行目录,作为 `WORKSPACE_DIR` 注入(默认 `/root/workspace`)。

`mcp.json` / `rules/` / `skills/` 为 `configRoot` 下的协议固定子路径(派生,不单独存)。

环境变量是厂商无关的通用注入通道:换非 Cursor 的 agent 镜像时,把其所需密钥经 `env`
注入即可,平台不依赖 Cursor。

---

## 5. 预览桌面能力(可选,应用预览)

开启预览能力的 Agent 节点需要在**同一沙箱网络命名空间**内打开应用页面,供人工复审(noVNC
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

### 5.5 直连预览 HTML 注入(可选,`PREVIEW_DIRECT`)

IP 直连预览只在新标签页打开 `http://<sandbox-ip>:$PREVIEW_PORT/`,Grasp 页面不再
iframe 内嵌它。跨源页面无法由 Grasp 注入脚本,参考实现在**沙箱内**做入站 HTML 注入,
不改网关发布面、不改应用监听口、不加 `<base>`:

- 平台注入 `PREVIEW_DIRECT=1`、`PREVIEW_PORT`。自动注入开启时
  `PREVIEW_PICK_SCRIPT_URL=/__grasp/preview-pick.js`(同域相对路径)。
  节点开关「自动注入」(`auto_inject`,默认开)对应 `PREVIEW_AUTO_INJECT`;显式 `0` 时不启动注入。
- `startup.sh` 后台执行 `preview-inject.sh`:先让 `preview-inject` 听 `17980`,
  再在自有 nat 链 `APPROVING-PREVIEW` 上
  `REDIRECT --dport $PREVIEW_PORT --to-ports 17980`。
- 注入层在 `/__grasp/preview-pick.js` 直接返回脚本,HTML 插入同域
  `<script src="/__grasp/preview-pick.js">`。不得注入
  `http://localhost:8080/preview-pick.js`:审批人浏览器 origin 是
  `http://IP:PREVIEW_PORT/`,打不开 Grasp 的 loopback。
- 注入层同时在 `/__grasp/live-overlay.js` 返回 **Live 实时变体**覆盖层。抽屉就绪后按节点配置发
  `{type:'grasp-embed:live-caps', enabled}`;`enabled` 时 `preview-pick.js` 从自身目录按需加载它,
  操作条出现「Live」按钮。页面 ⇄ 抽屉消息:`grasp-embed:live`(页面发起的请求 `{op, sid, reqId, …}`,
  或视图同步 `{op:'state', sid, current, mode}`)、`grasp-embed:live-ack`、`grasp-embed:live-sessions`、
  `grasp-embed:live-cmd`(对话卡片驱动页面)。变体由 Agent 写进源码(`data-grasp-live` /
  `data-grasp-variant` 标记),经 HMR 渲染,注入层不改写任何业务内容。
- 注入层同时在 `/__grasp/page-control.js` 返回页面操作执行器。用户在抽屉里打开
  「允许 Agent 操作页面」后,`preview-pick.js` 才按需加载它(与自身同目录),
  不注入到 HTML。两份脚本都由 `server/internal/handlers` 下的同名文件同步。
- 脚本在页内画 Pick 操作条(Shadow DOM)。没有对话抽屉时,点选暂存在页内
  (最多 20 条,存 `sessionStorage`,同标签页整页跳转后仍在)。
- **对话抽屉**:Grasp 打开预览时在片段里带一次性票据
  `#__grasp_embed&run=<runId>&node=<nodeId>&ticket=<ticket>&theme=<dark|light>&lang=<zh-CN|en>`(票据 60 秒,只能兑换一次;
  `theme` / `lang` 是打开时 Grasp 的主题和界面语言)。
  脚本读到后立即从地址栏去掉,再请求同域 `GET /__grasp/embed-origin?ticket=&node=`。
  注入层用沙箱环境里的 `GRASP_ARTIFACT_URL` / `GRASP_ARTIFACT_TOKEN` 调
  `GET <GRASP_ARTIFACT_URL>/embed-origin?ticket=&nodeId=`(Bearer run token,不消耗票据),
  只在 Grasp 确认后返回 `{origin, runId, nodeId}`;缺凭证、票据无效或 origin 不是纯
  `http(s)://host[:port]` 时一律 404,脚本退回无抽屉模式。抽屉的 origin 只信这一步的
  结果,不信 URL。
- 抽屉是 Shadow DOM 里右侧的 iframe:`<origin>/embed/runs/<runId>/nodes/<nodeId>/chat#ticket=<ticket>&theme=<theme>`。
  该页用票据换对话凭证后存在自己的 `localStorage`;`{origin, run, node, open, theme, lang}` 存在应用页的
  `localStorage`(不含票据)。同一浏览器里整页跳转、新标签和关掉再打开同一地址都会用已存凭证重建抽屉。
- **直接打开预览地址**:地址栏没有票据、也没有同一浏览器里仍有效的抽屉凭证时,不建抽屉,也不会自己去要票据。
  右下角「取点」「对话」照常显示但禁用,悬停提示从 Grasp 预览页重新打开。票据只由登录后的 Grasp 在点击地址或
  「新标签打开」时签发。抽屉凭证失效(过期、撤销)时向页面发 `{type:'grasp-embed:session', ok:false}`,
  页面同样置灰两个按钮并收起抽屉。
- 抽屉就绪后发 `grasp-embed:ready`(仅认 `source` 为抽屉 iframe 且 `origin` 相符);之后每次
  点选以 `{type:'grasp-embed:pick', payload:{selector, tagName, text(≤120), outerHTML(≤1024), url}}`
  发往抽屉 origin,页内不留列表。就绪前的点选和抽屉出现前暂存的点选排队补发。
- 抽屉标题栏可切换深/浅色:操作条和抽屉一起换,并向抽屉发 `{type:'grasp-embed:theme', theme}`
  (就绪时也发一次)。抽屉页只跟随显示,不改用户在 Grasp 里保存的主题。
- 语言反过来由抽屉决定:就绪时和 Grasp 界面语言变化时,抽屉向页面发 `{type:'grasp-embed:lang', lang}`,
  操作条和 Live 浮层随之切换中英文。没有收到时依次用片段里的 `lang`、已存的抽屉记录、浏览器语言。
- 抽屉只能对话,不能确认/驳回;这些仍在 Grasp 页面完成。
- 对改写的 HTML,注入层保留 CSP 响应头和页面内的 CSP `<meta>`。新增许可限于预览脚本、
  带 nonce 的 Grasp 样式、同域 `/__grasp/embed-origin` 和当前运行的 `/embed/runs/<runId>/nodes/` iframe 路径。
  浏览器所用的 Grasp 域由票据校验。应用的 `frame-ancestors` 等指令及报告策略继续生效。
  CSP 响应头含 `sandbox` 或有效策略明确禁用脚本时,注入层跳过该 HTML。
- 回环(应用 ← 注入进程)走 OUTPUT,不进 PREROUTING,不会环。
- 注入进程**不得**听 `PREVIEW_PORT`(平台 `set_preview` 的监听检查按该口找应用进程)。
- 进程挂了必须拆规则或立刻拉起:箱外 `ProbeHTTPPort` 打的是发布口,会走 REDIRECT;
  规则在而进程死 = 应用其实活着也会探失败。上游不可达时注入层不写 HTTP 状态
  (避免探活把 502 当成健康)。
- 只改 `text/html`; WebSocket `101` / 非 HTML 原样转发;保留 `Host`;不改 `Location`。
- 已知限制:明文 HTTP; brotli 响应不改写; CSP nonce / `strict-dynamic` 仍可能挡脚本;
  仅 IPv4 `iptables`; 只覆盖 `PREVIEW_PORT`。无 `iptables` / 非 privileged 时跳过。
- 注入层未运行时(如 `PREVIEW_AUTO_INJECT=0`),Agent 在 HTML 入口手写
  `<script src="$PREVIEW_PICK_SCRIPT_URL"></script>` 兜底。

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
| 直连预览注入 | `preview-inject` + `preview-inject.sh`;`PREVIEW_DIRECT=1` |
| 运行时包 | `grasp-bootstrap.sh`(镜像)+ `scripts/build-sandbox-runtime.sh` 产物(平台下发);`services.sh` 管理常驻服务 |
| 鉴权密钥 | `CURSOR_API_KEY`、`GITLAB_TOKEN` 等仅参考实现需要 |

---

## 一句话

**任何镜像,暴露约定端口、实现 `capabilities` / 会话、按声明接受配置注入,
并在需要时提供沙箱内预览桌面(CDP + websockify),即可被工作流当作沙箱 ——
无论内部是不是 Cursor / Git / GitLab。**
