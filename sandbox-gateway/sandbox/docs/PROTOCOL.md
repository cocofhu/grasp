# 项目沙箱协议（WSP/1）

同一项目的所有会话共用一个沙箱。处于同一工作区的助手会直接看到彼此写入的文件，包括尚未提交的改动。
不同工作区可以用 Git 工作树分别检出代码。主会话可以调用 `create_session` 新建同一工作区的空侧聊，再调用 `send_message` 排入任务。`list_sessions` 和 `get_messages` 用于查询状态和增量读取已发布的消息。侧聊可以读取父会话，没有反向发送或跨工作区操作。

每个会话使用独立的 CLI 进程、原生会话、配置目录和 MCP 授权。多个进程仍共享文件系统、网络与系统用户，
因此这个隔离用于防止串话和误用配置。不同用户需要独立沙箱。

## 0. 传输与端点

- Runner 主动连接本池 Gateway，使用 session 流将 HTTP 和 WebSocket 请求交给本地套接字。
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
| IDE(可选) | IDE 流 | 浏览器内编辑器,纯参考实现 |
| 预览桌面(可选) | CDP 和桌面流 | 沙箱内 headed 浏览器;见 §5 |
| 运行时忙闲 | Runtime 的 `Activity` 流 | Server 通过已认证的连接读取一个字节，0 表示空闲，1 表示忙碌。见 §4.2 |

---

## 1. 能力发现(握手)

`GET /api/capabilities?chat=<id>` → 能力描述符。客户端据此判断当前会话能否
上报用量,并对缺失能力**安全降级**。

```json
{
  "protocol": "wsp/1",
  "agent":   { "runtime": "cursor-sdk", "name": "...", "version": "..." },
  "session": { "ws": "/ws", "events": "/api/events", "tokenUsage": true, "steer": true, "resume": true },
  "ide":     { "codeServer": true },
  "preview": { "vnc": true },
  "desktop": {
    "available": true,
    "statusPath": "/api/desktop/status",
    "controlPath": "/api/desktop/control"
  },
  "config": {
    "mcp":    { "path": "<configRoot>/mcp.json", "schema": "mcpServers" },
    "instructions": { "path": "<configRoot>/AGENTS.md" },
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
- 内置终端使用 Terminal 流，工作区命令使用 SSH 流。两者都通过 SSH 认证。

---

## 3. 会话能力

平台以 `GRASP_PROJECT_RUNTIME=1` 启动项目沙箱。就绪探针 `/ws?probe=ready` 只做握手，空项目也能正常就绪。

1. 平台通过 `PUT /api/chat-bindings/:id` 准备 CLI。请求中包含 `cwd`、`env`、`files`、工具配置指纹 `toolFingerprint` 和可选的 `platformTools`。后者只含当前助手获准使用且已安装的工具描述，随绑定正文签名，供原生 CLI 在首轮开始前发现工具。工作目录必须位于项目根目录下。配置相同会复用当前进程，授权变化会替换空闲进程。执行中的进程会拒绝替换。
2. 成功返回 `204` 和 `X-Grasp-Generation`。连接 `/ws?chat=<id>` 时携带这个值。旧连接不能附着到新进程。事件、队列、模型与能力查询也必须指定 `chat`，不存在的会话直接报错。
3. `DELETE /api/chat-bindings/:id` 释放对应进程。重复释放安全，其他会话和共享文件保持不变。助手原生记录留在该会话自己的目录，供重新连接。

平台使用沙箱口令作为 HMAC-SHA256 密钥。签名原文依次为 `grasp-chat-v1`、HTTP 方法、包含查询串的 URI、进程代号，各行以换行结束，最后附上请求体原始字节。十六进制签名放在 `X-Grasp-Chat` 头中。

项目会话在 `/ws` 上准备助手，不能在此提交 `chat` 或 `chat_command`。Server 将原 Worker 代次与派发检查点一起保存。每轮使用单独的 Turn 流，操作号取已保存的用户消息 ID 经 `link.TurnOperation` 计算的值，租约接管仅改变 `epoch`。Runner 校验开流操作号与签名 URI 中的 `operation` 一致。以下两个请求均带 `chat`、`operation`、`epoch` 查询参数和原 `X-Grasp-Generation`。

- `GET /api/turn/start` 升级后只提交一次 `{op:"turn/start", opId, epoch, text, images?, deadlineSec?, idleSec?}`。Worker 在接纳后回送 `{op:"turn/accepted", opId, epoch, chatId, generation, after:0, sessionId, resumed, running?, queue_entries, eventLog, ...}`。开流和升级成功都不能确认已接纳。
- 手动压缩沿用同一受管通道。仅当准备连接的 `connected` 同时返回 `capabilities.compact: true` 和正整数 `compactGeneration` 时，发送 `{op:"turn/start", opId, epoch, compactGeneration}`，省略正文和图片。代次必须对应当前有历史的原生会话。能力缺失时使用历史摘录。
- Worker 发送同一操作的 `context_command` 事件，携带 `command: "/compact"`、`opId` 和 `compaction`，随后用 `prompt_done` 上报本次模型用量。只有 `unsupported` 明确保证未执行，允许安排摘录。`unknown`、`failed`、`cancelled` 不触发自动重发。`beforeTokens`、`afterTokens` 表示工具报告的上下文大小，与模型用量分开。
- `GET /api/turn/observe` 还需带查询参数 `after=N`，表示 Server 已连续确认到的原序号，起点为 0。升级后不发提示词。原 Worker 在入队锁内核对操作号。已接纳则回显 `after`，`eventLog` 仅包含该操作在 N 之后的事件。控制器随后跟随实时输出。若从未接纳，原 Worker 禁止迟到的启动，再回送 `{op:"turn/retired", opId, epoch, chatId, generation}`。
- 在同一路径带上一个或多个 `receiptCallId` 时，原 Worker 只查询当前操作留存的匹配工具结果，包括已确认前缀中的结果。查询回显 `after`，省略时为 0。查询不接管轮次、不推进代次，也不订阅后续输出。
- 即使 Worker 和执行租约的代次都没变，持有 Runner 连接的 Gateway 也会在两种升级和每条客户端数据消息完成前复核连接归属。交接后旧流不能再启动、取消或追加输入。
- 回执必须同时匹配操作号、租约代次、会话与原进程代次。断线后按原身份核对，同一会话的后续轮次等待。接回后的 `cancel` 和 `steer` 携带当前 `opId` 与 `epoch`。

Server 同时保存 Chat、沙箱启动绑定和 `X-Grasp-Generation`。后者由 Runner 启动号和 Worker 实例号组成，Gateway 重新登记不会改变这两个号。Runner 验签后只查对应 Chat。换绑期间暂缓确认。登记稳定且原 Worker 已退出或被替换时，观察请求返回 HTTP 410 和 `X-Grasp-Turn-Loss`。证明使用沙箱密钥，覆盖原始请求 URI、原 Worker 代次、当前启动号和当前实例（空值表示缺失）。普通 HTTP 状态或其他操作的证明不能结束原轮次。

沙箱启动绑定已更换或原进程丢失得到确认时，已提交的终态优先，无需等待消失的 Worker 返回 `turn/released`。完整的连续终帧可重建结果。缺少完整结果时保存中断状态。外部操作缺少业务回执时仅暂停当前 Chat，保留后续消息和顺序。

受管轮次的每个 `op:"event"` 帧在顶层携带 `turnSeq`。原 Worker 按 Chat 和操作号从 1 连续编号，包括工具事件与 `prompt_done`。快照和实时流共用原帧，重复序号只交付一次，相同文字在不同序号下各自保留。Server 遇到缺口先等候补齐，超时后用最后的连续位置重新观察。缺少序号、越界游标或不匹配的回执不能推进进度。`after` 不表示终态已落库。

### 最终回答的交付

下列控制帧共用 `opId`、`epoch`、`chatId`、`generation`、`turnSeq`。序号取原 `prompt_done` 的位置，后到的工具结果和历史中的文本折叠都不会改变它。

1. 原 Worker 将有序输出保存在本进程的 Chat 中。生成终帧后，在仍连接的 Turn 流上每秒用 `turn/confirm` 催收。催收没有正文，不占事件序号。断线即停止该流的计时器，保留未确认结果。
2. Server 在持有队首和有效认领的事务中写入助手消息、终态和归档。带终态的 `reply:<原用户消息 ID>` 及其中同操作的完成帧构成交付回执。压缩命令将结果和原操作的最小完成帧保存在原系统消息中，沿用同一回执号。提交后读取回执并复核租约，发送 `turn/ack`，附 `replyId`。同一催收返回相同的回执。用户消息的受理回执、工具占位行和未提交写入均不能确认。
3. Worker 在入队锁内核对当前操作和租约，校验 Chat、原进程代次、完成位置和从 `replyId` 还原的操作号。匹配后清除两个事件索引中的该轮载荷，保留防重身份、位置和回执号，返回 `turn/released`。重复确认不再执行工具。
4. 若连接中断，Server 经当前 Gateway 在原 `GET /api/turn/observe` 上带 `final=1&after=<完成位置>`。只允许核对同一 Worker 已完成的原操作。Worker 立即发 `turn/confirm` 或已有的 `turn/released`。这个流不接受启动、取消、追加或工具查询。接管后的 `epoch` 随租约更新，回执本身不变。

确认等待与浏览器订阅无关。没有到 Server 的反向连接或 Redis 确认表。Worker 内存不能跨进程退出或沙箱重建恢复。另一进程上的空记录不能证明执行结果，不能据此重放提示词或工具。

有平台工具授权时，Server 在新连接的私有升级请求中通过 `X-Grasp-Platform-Endpoint` 和 `X-Grasp-Platform-Authorization` 提交本轮授权。复用已释放的执行连接时，授权随新一轮私有启动帧提交。Runner 在转发前移除凭据，通过会话与 Worker 校验后，将授权按原操作号和代次保存在进程内存。观察请求不重发凭据。Server 在取消和结束时撤销授权。请求 URI、提示词、回执、Agent 环境和配置均不携带平台凭据。

Worker 启动时通过私有管道接收公开工具定义。执行前依次检查进程寿命和沙箱唤醒状态、启动配置、工具绑定和客户端健康状态。如果只有上一轮的授权已过期，支持按轮调用的客户端可以保留进程。每轮打开独立的 Worker 控制连接，连接固定到本轮的授权，拒绝同时从 stdio 调用。追加消息沿用本轮绑定。压缩操作不激活工具。

- Codex 在 `thread/start` 注册动态工具，按 `turn/start` 回执校验 `item/tool/call` 的 `threadId` 和 `turnId`。恢复线程时核对原线程和工具定义的指纹。未知版本、旧线程、定义不匹配或存在额外的 MCP 策略时保留 stdio 通道。
- Cursor 在每次 `send` 的 `local.customTools` 注册回调。回调只引用所属发送操作，Worker 和 Node 桥接程序均核对本轮标识。
- 其他客户端通过 `grasp-runner mcp --stdio` 访问 `grasp-tool`。命令仅转送按行分隔的 MCP JSON-RPC 消息。原管道随轮次过期，需要新管道的常驻客户端在下一轮开始前重启并恢复原生会话。

Runner 通过 Linux Unix 域套接字的对端进程信息、可执行文件和父进程链核对 Worker 归属。只有对应 Worker 本身能在开始执行时按原操作号激活授权。CLI 只能请求已声明的工具，不能选择会话、轮次、授权或转发地址。Runner 收到请求开头时固定该轮授权，仅由 Runner 将凭据交给 Server 的 MCP 接口。结束、取消、Worker 退出或后续轮次会撤销旧授权并中断在途调用。迟到的请求和响应不能转入下一轮。

WebSocket 使用 JSON 帧。用户发送的正文保持原样，浏览器工具不会附加平台说明。附件引用只来自本次选择，压缩命令只处理当前会话。

- `→ {op:"connect", connectId?, cwd?, fsRoot?, mcpServers?, autoPermission?}`
- `← {op:"connected", connectId, sessionId, resumed, eventLog, totalTurns, hasMoreTurns, agent:{name,version}, ...}` ——
  `resumed` 为真表示这个 Agent 接回了原生会话（如后端重启后接回上次的对话），对话上下文仍在 Agent 内。
  `connectId` 原样带回所应答的 `connect`；新连接收到的当前状态和其它请求触发的广播（如换模型）为空串，等待握手的客户端只认自己的 `connectId`。
- 独立控制台使用 `→ {op:"chat", text, images?, opId, deadlineSec?}` → 流式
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

### 4.1 启动包交付

镜像入口使用本池 Gateway 下发的 `GRASP_RUNTIME_URL` 获取清单。地址绑定清单摘要，`SANDBOX_INJECT_HEADERS` 只携带本次 Bearer 凭据。下载仅使用同一来源，不跟随重定向。Gateway 核对池、实例、分配身份和代次，逐包向 Server 的内部入口取回指定批次的原始内容。

首次创建与冷恢复都先验证 Git、可选配置和运行包的长度、SHA-256 及归档，再切换配置和 `current`。失败时保留旧内容并退出。普通启动可复用校验过的运行包，缺少本地副本时按本池清单补齐。启动钩子 `/root/.sandbox/init.d/*.sh` 仅在批次成功后执行。

### 4.2 运行时包(参考实现)

参考实现的镜像只含环境与启动器 `/grasp-bootstrap.sh`;`startup.sh`、`backend`
等逻辑打成运行时包(`scripts/build-sandbox-runtime.sh`),由平台下发:

- 启动:Gateway 下发清单地址和独立的本次授权。容器入口 `grasp-bootstrap.sh fetch`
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
> 内置命令经 `grasp-desktop browser-mcp` 代理启动，项目会话默认在后台工作。

### 5.2 桌面和浏览器连接

CDP 和桌面进程仅在沙箱的回环地址监听。Server 在 Runtime 已认证的连接上打开对应的服务流。经平台会话和项目权限检查后，用户可访问以下路径。

- 浏览器通过 `/sandbox-vnc/:sandboxId/ws` 收发 RFB 和 JSON 控制消息。客户端在同一连接上用 `ready.viewer` 发出 `audio` 开关。服务端发送的二进制帧以字节 `1` 标记 RFB，以字节 `2` 标记 PCM，浏览器发出的 RFB 不加标记。
- Server 到沙箱的画面 `/` 和声音 `/audio` 各用一条独立的 Desktop 流。沙箱端仍使用原始 RFB 和 s16le 交错立体声 48 kHz PCM，每帧 20 ms，静音帧不发送。

- 声音:`pulseaudio` 加载 null sink `grasp`(socket `/tmp/grasp-pulse/native`,经 `PULSE_SERVER` 给 Chromium 与桌面应用),`vnc-ws` 每个 `/audio` 连接用 `parec` 录 `grasp.monitor`。镜像无 `pulseaudio` 时桌面无声,`/audio` 返回 503。
- 建议 `--shm-size≥1g`,避免 Chromium `/dev/shm` 耗尽。
- 不做传统 VNC 8 字符密码;隔离靠发布面 + 平台 Session,不靠 RFB 鉴权。

### 5.3 导航目标(隔离)

平台经 CDP 让沙箱内 Chromium 打开的 URL 必须是:

```
http://127.0.0.1:<port>/
```

其中 `<port>` 为 Agent 经 `set_preview(port)` 注册的应用端口。流量不出沙箱网络命名空间。

### 预览页面

应用监听沙箱回环端口。Server 校验会话与预览登记，通过 Runtime 访问应用，在页面响应中加入元素选择脚本。独立预览域名由 Server 提供专属的脚本与抽屉票据入口。

### 5.4 生命周期

- 预览桌面随沙箱 Create/Destroy;销毁后 CDP/websockify 不可达,平台应断开预览 WS。
- 同一沙箱默认**一个 X 桌面**。多个查看者可以同时观看，会话间的键鼠操作互斥。内置助手可在不同标签页并行工作，共享 Chromium 的 Cookie 和登录状态。
- `capabilities.preview` 声明本镜像是否具备该能力;缺省视为不支持。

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
- 控制面给同一会话的内置桌面、Chrome DevTools 和本机 Blender 代理设置相同的 `GRASP_DESKTOP_CHAT`。该标识为会话 ID 的 SHA-256 十六进制摘要，只用于协调输入。
- 键鼠、聚焦窗口、启动桌面程序和主动切到前台的浏览器调用竞争 `/run/grasp-desktop/control.input` 文件锁，直到操作完成。其他会话立即收到忙碌提示，无需排队。截图和窗口列表始终可用。前台操作完成后保留 5 分钟，下一次前台操作会续期。回合结束、取消或 Worker 退出会释放本会话的保留权。迟到的工具响应不能恢复已经释放的保留权。
- 查看者和会话保留信息在 `control.guard` 保护下原子写入 `control`。最后一位查看者交还或心跳过期时，原会话仍在执行的任务重新获得 5 分钟。桌面键鼠需要新的桌面截图。页面操作需要该 Chromium 标签页的新快照或截图。两者分别确认，再次接管时失效。接管前已过期的会话不会恢复。
- 默认 Chrome DevTools MCP 用 `get_tab_id` 将各自的 `pageId` 对应到 Chromium 标签页。`new_page` 默认 `background=true`，`select_page` 默认不切换前台。显式 `background=false`、`bringToFront=true` 和无法定位页面的操作需要桌面操作权。各会话可以并行操作自己的后台标签页，共享浏览器登录状态。
- 可能触发弹窗的调用（包括点击、按键、导航、脚本及未知工具）执行期间持有 `control.input` 共享锁。前台由其他会话保留时，这些调用立即返回占用提示。读取各自的页面快照、截图和日志不受影响。
- 代理从发送 `new_page` 到登记标签页归属期间持有 `control.opening` 共享锁。创建期间，其他连接可以继续新建页或使用自己创建的页，暂时不能操作尚未确认归属的页。登记失败时提示先核对页面，避免重复打开。新建页由创建它的 MCP 连接保留到关页或连接结束。代理根据完整的页面列表清理用户手动关闭的标签。持有标签页的空闲连接每 30 秒检查一次，用户接管时跳过检查。
- 已有页从首次修改或主动切到前台起，保留至任务结束或该页空闲 5 分钟。代理在查询标签页前记录本轮标识，发起操作时在 `control.guard` 下再次核对。回合结束时删除该标识和已有页的保留记录。
- 本机 Blender 预设沿用 `grasp-desktop browser-mcp --` 代理入口以兼容旧版运行时。同一实例按工具调用互斥，收到相应请求的结果后释放，不占用键鼠。用户接管期间拒绝新的内置桌面输入、浏览器和 Blender 操作。
- 新建或冷重建沙箱才会使用新版运行时。原生 noVNC 查看者之间的输入、外部 CDP 客户端、自定义工具及直接运行的桌面命令不使用此锁。共享桌面只适用于相互信任的参与者。

---

## 6. 参考实现(reference-only)

| 协议能力 | 本目录参考实现 |
| --- | --- |
| 会话 | ACP agent 经 backend 桥接(ACP/JSON-RPC) |
| IDE | `code-server`（Unix 套接字） |
| 预览桌面 | `vnc-preview.sh`(Xvfb + Chromium + x11vnc + websockify),始终启动;桌面镜像另起 `desktop-session.sh` |
| 运行时包 | `grasp-bootstrap.sh`(镜像)+ `scripts/build-sandbox-runtime.sh` 产物(平台下发);`services.sh` 管理常驻服务 |
| 鉴权密钥 | `CURSOR_API_KEY`、`GITLAB_TOKEN` 等仅参考实现需要 |
