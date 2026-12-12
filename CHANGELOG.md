# Changelog

All notable public-release changes are documented here.

## Unreleased
- 打开工作流对话或切换模型时，侧栏只列出一次该运行，避免将关联会话重复计入个人任务。

- 点击聊天消息中的「@ 产物」文件引用，会在当前页弹窗预览发送时的版本，也可以在窗口内下载原文件。

- 审计、MCP 摘要和 Agent 时间线遮蔽更多凭据格式。审计保留 Token 用量和作者字段，中文及 emoji 在摘要边界处完整显示。

- 单 Agent ZIP 导入限制上传和解包资源。超限时返回可翻译的错误，并保留原工作区内容。

- 升级前请备份数据库和附件。未结束的旧引擎运行会取消，历史运行、节点和产物保留只读，旧审批、节点对话和访客记录会删除。`/v1` 的 `waiting_human` 现在表示「等你回复」。详见[升级与回滚手册](docs/dev/workflow-session-upgrade.md)。
- Agent 编辑器和画布移除运行后的人工复审选项。自动评审继续按声明的判定产物流转，支持应用预览的 Agent 仍可展示预览。

- 工作流运行页统一使用 Solo 对话，历史运行可查看流程和产物。移除审批收件箱、看板、公开审批与预览分享页面、人工接管和页面控制入口。登录后的预览抽屉保留取点标注。

- 工作流统一通过 Solo 会话执行。自动节点按 Agent 声明的产物和判定结果流转。公开审批、公开预览分享、访客对话、人工接管和 Live 页面控制接口已移除，登录后的预览抽屉与取点标注仍可用。

- 工作流画布只支持输入、Agent、输出节点和成功、回退连线。旧图仍可打开，须移除赋值、分支、人工门禁、失败连线和连线条件后再保存、发布和启动。可在回退连线上设置回退次数，未设置时最多回退 3 次。

- 每次运行在同一会话和沙箱内切换 Agent，服务重启后从数据库中保存的节点和回合继续。排队运行遇到沙箱配额已满会继续等待。旧的执行路径开关已移除。

- 发起人可在对话中确认并流转，也可通过 SSH 网关连接本次运行的沙箱。使用 API Key 时沙箱归密钥创建者。其他成员只读，管理员操作和 SSH 连接会记入审计。

- Codex 模型组可选择 GPT-6.3 Astra（`gpt-6.3-astra`），默认推理档位为 `low`，支持常规推理档位和 Fast。配置同一模型的 OpenAI 官方 Responses API 连接也可启用 Fast。此模型需要沙箱内的 Codex CLI 为 0.177.0 或更新版本。使用旧镜像时，请用包含新版 CLI 的镜像创建沙箱。

- 更新服务端和沙箱镜像的 Node.js、Debian 运行依赖与 code-server，将 Trae CLI 升级到 2.x，并清除首次镜像扫描的临时例外。

- Go 构建与沙箱工具链升级到 1.26.12，服务端、沙箱网关和沙箱运行时更新 `golang.org/x/net` 到 v0.64.0，修复 HTTP 与 MIME 相关安全问题。
- 向不存在的 Run 提交预览反馈时返回 404，服务端在保存附件前校验 Run。

- Solo 的 Agent 自动重建遇到临时故障后，下一次发送会尝试恢复原会话。

- 修复 Solo 沙箱首次启动与断线重连后配置不一致的问题。Solo 现在从一开始就加载平台的 grasp-tool 规则，包括切换模型组或编码工具后用 `get_history` 接续任务的说明，规则中不再提及仅工作流可用的 `node_complete`、`list_run_history` 和 `get_history_detail`。重连时重建的配置目录也会包含共享 Agent 目录中的规则和技能，并保留 CodeBuddy staging 的路由设置。
- Solo 的 `get_history` 返回回合内补充消息的图片附件引用，模型或编码工具切换后可以继续读取近期图片。

- 澄清待办遇到已缺失的节点时继续处理其余条目。

- 会话工作流在重连或重建沙箱后仍使用启动时保存的运行变量，保留节点完成和运行历史工具说明。

## 5.1.0 — 2026-12-10

- 侧栏的 Run 与 Solo 菜单仅在沙箱网关确认支持空闲回收时显示「永不自动回收」。Docker 和 Kubernetes 环境在沙箱创建和服务重启期间也会隐藏该选项。

- 修复不选 `@ 引用` 插件的构建（如 `plugins.minimal.yaml`）中，首页、Solo、运行对话、审阅与预览分享的输入框不显示、无法发送消息的问题。

- Plugin API：`internal/plugin` 新增 `Host.Handle`、`Host.Routes`、`Route` 与 `PluginRoutePrefix`，插件可以认领所实现模块的现有核心路由，或在 `/api/plugins/<名称>/` 下新增路由；新增 `Claim`、`WithClaim`、`ClaimFrom`，核心用它们把鉴权后解析出的值交给插件处理器。`@ 引用` 的 7 条候选搜索路由改由内置插件处理，默认构建的路径、中间件、响应和错误不变；未选中引用插件的构建不再注册这些路由（此前返回 400 `reference_scope_unavailable`，现在为 404）。均为新增，既有插件无需迁移。

- Plugin API：新增核心能力槽 `internal/solo/api` 的 `References`（`ReferenceIndex`）与 `ReferenceHistory`（`ReferenceReader`），使用它们的插件需在 `coreModules` 中声明 `solo`；`internal/conversationwire` 新增 `SoloCandidate`。`internal/reference/api` 的 `Bindings.Solo` 与 `MergeBindings` 标为废弃，`Bind` 不再读取传入的 `Bindings`（传空值即可）：五类引用来源都改为读取核心能力槽，内置插件已迁移，废弃标识符将在后续小版本删除。插件现在在核心服务创建之后、引擎开始调度之前加载。

- Solo 会话首次进入只加载最近约 10 轮消息，向上滚动接近顶部时自动加载更早的消息，轮次很多的会话打开更快。

- 修复 Solo 使用 Cursor 时，在命令运行中「立即引导」会让 Cursor 把这条命令移到后台、Agent 不再等它的结果就提前收尾的问题。引导消息现在等当前工具调用结束后再送达；回合在此之前结束时，这条消息作为下一轮运行。沙箱运行时更新后生效。

- Plugin API：新增核心能力槽 `internal/codehosting/api` 的 `GitHubReferenceCapability`（类型 `GitHubReferenceAccess`），使用它的插件需在 `coreModules` 中声明 `platform`；`internal/conversationwire` 新增 `ReferenceHintError` 与 `ReferenceAccessOK`、`ReferenceAccessDenied`、`ReferenceAccessUnchecked`。`internal/reference/api` 的 `Bindings.Issue`、`Bindings.Pull`、`Bindings.Discussion` 标为废弃：GitHub 引用改由插件读取上述能力槽实现，内置插件已迁移，这三个字段将在后续小版本删除。

- Plugin API：前端 `web/src/plugins/api` 新增 `FeatureRegistry.registerConversationWidget`（对话工具栏与输入框上方的组件）、`ConversationWidget` 等上下文类型，以及 `featureHttp`、`renderMarkdown`、`codeHighlighter`、`ApiSchemas`；`features()` 增加 `toolbarWidgets` 与 `composerWidgets`。服务端新增核心能力槽 `internal/workspacechanges/api` 的 `Feature`。均为新增，既有插件无需迁移。工作区改动成为内置插件 `workspace-changes`，默认构建行为不变；未选中该插件的构建不记录工作区改动，也不显示入口。

- 修复 Solo 长时间运行的回合在重新打开页面后丢失后半段过程、最终回复和中途补发消息的问题。此前已经被截断的回复，重新打开后会补全最终回复的文字。回合进行中打开或重连页面时，也能看到完整过程。

- Solo 会话打开时只加载最近的消息，较长的会话打开和重连更快。在会话顶部或对话定位栏可以加载更早的消息。

- 账号、登录与设备登录的错误提示统一由错误码目录翻译，此前只显示英文原文的几种错误现在有中英文文案。

- 保存空白文本产物时，中文界面会显示「内容不能为空」。HTTP 错误和 WebSocket 拒绝提示中的校验详情也会跟随请求语言。

- 预览分享页、公开审批、嵌入式会话和 Live 变体按界面语言提示失败原因。链接失效、权限不足或回复失败时，访客可以看到中英文提示，内部服务诊断只写入服务端日志。

- 切换语言重跑新手向导时，Solo 会为新会话切换默认语言和内置说明。沿用当前语言时，用户改写或删除的说明会静默保留。换语言时遇到自定义说明，或配置语言与内置说明冲突时，完成页会提示到 Agent Studio 检查。

- Agent 读取带上下文的目录错误时，也能看到所选语言的原因。

- 修复 Solo 在 Cursor 启动本轮时点击「停止」后，后台仍在运行、下一条消息报 `a turn is already running` 的问题。沙箱运行时更新后生效。

- 工具时间线中，浏览器与桌面操作类工具（Click、Fill Form、Take Screenshot、Navigate Page 等 chrome-devtools / desktop MCP 工具及 `computer` 工具）改用新的电脑图标，与应用预览的显示器图标区分。工具时间线的图标整体上移 1px，与文字视觉居中对齐。

- 原来的星形闪光图标已全部替换为新的六边形核心图标，覆盖工具时间线中的通用工具步骤、Live 日志的思考、模型选择、自动选择角标、新手向导和设置页，沙箱与注入页面也同步更新。

- 修复 iPhone 上在对话输入框输入 `@` 后，引用面板被键盘挡住、看起来没有弹出的问题；面板现在显示在输入框上方。

- 修复沙箱桌面连续粘贴本机文本时偶尔粘出上一次内容的问题。剪贴板检查超时，或旧运行时写入后暂时读不到剪贴板版本时，都会使用本次粘贴的本机文本。桌面预览启动时即禁止向观看者广播剪贴板内容，运行中的桌面也会在热更新和后端启动时重新应用这项设置。

- 英文新手向导会将英语写入发布的工作流。共享沙箱切换节点、Solo 重连或切换模型时，会话记录和沙箱工具跟随已保存的语言。工作区的新 MCP 审计摘要可随界面切换中英文，历史摘要保留原文。

- Agent 和工作流接口支持填写 `zh-CN` 或 `en`。已启动的 Run 和 Solo 会话会保留各自的语言配置，供后续双语提示词使用。

- Agent Studio 的 Agent 设置和新建 Agent 向导可以选择 Agent 语言，新建时默认取当前界面语言；工作流编辑器的「详情」里可以设置 Agent 语言，或选择「跟随各 Agent」，并提示哪些 Agent 的语言会被工作流覆盖。Run 的 Agent 节点和 Solo 会话的沙箱信息里显示实际使用的语言。未设置语言的 Agent 和工作流保持中文。

- 语言为 `en` 的 Solo 会话，Agent 收到的上下文改为英文：沙箱恢复、模型切换和压缩后的对话前言，用户要求汇总，@ 引用块，以及 `get_history`、`read_reference` 两个工具的说明和返回。工作流复审中的引用块按节点语言生成。中文会话收到的内容不变。GitHub 引用因权限失败时，引用标签上的原因按界面语言显示。

- 语言为 `en` 的 Agent 看到的 MCP 工具说明、工具返回与错误、产物 Markdown 和判定原因都改为英文；Live 页面候选的请求、上下文和聊天气泡同样按节点语言显示。中文 Agent 不变。

- 语言为 `en` 的 Agent 在沙箱里加载英文的平台规则与技能（原规则要求“全程使用简体中文回复”），从内置模板新建时使用英文角色包；英文界面完成新手引导后，创建的 Agent 和 Solo Agent 语言即为英文。已有 Agent 的工作区文件不受影响。

- 语言为 `en` 的工作流 Agent，平台发给它的协议说明改为英文：产物要求、澄清与预览规则、完成标记、确认流转与提交收尾、各类补写提醒、上下游交接、沙箱资源与时限，以及会话中断后恢复时附带的对话记录。中文 Agent 收到的内容不变。

- 英文界面下，接口错误不再显示服务端写死的中文：分享页、嵌入页、Live、版本记录、GitHub 引用、Solo 和沙箱相关的报错都带错误码，由浏览器按界面语言显示。工作区版本记录的保存说明可以留空，列表按来源标注。沙箱代理不可达时的错误页按浏览器语言显示。

- 语言为 `en` 的 Solo 会话与沙箱，平台写入的状态和失败原因改为英文：停止、恢复、关闭、重启时的系统消息，切换编码工具或模型失败的原因，沙箱恢复、清理、回收未完成的提示，本轮被中断、被拒绝或执行失败的说明，以及排队已满的提示。工作流沙箱跟随节点语言。SSH 网关连接沙箱失败时按沙箱语言提示。中文会话显示的内容基本不变，少数提示与界面同一错误码的文案对齐（例如「会话已关闭，请先重新启动」）。

- 语言为 `en` 的工作流，平台写入的节点结果与失败原因改为英文：等待审批或回复、分支命中、校验失败、未调用 node_complete、接管提示、服务重启中断等；运行失败横幅、`run_error.json` 与日志缺失说明按运行的语言显示（各 Agent 节点语言不一致时为中文）。发给 Agent 的访客对话说明、页面操作 session 提示、标注范围和平台代写的交接说明也按节点语言生成。

- 工作流运行相关接口的报错带错误码，英文界面显示英文：续跑、确认并流转、复审与澄清排队、Live 变体、启动时的输入与 Agent 校验、启动模型、绑定仓库、门禁与运行产物编辑、标注保存等。产物编辑错误的码 `session_busy`、`invalid`、`run_not_editable` 改为 `artifact_session_busy`、`artifact_invalid`、`artifact_run_ended` / `artifact_run_running`，与 Solo 的同名码不再冲突。英文工作流的输出卡片标题与失败说明、运行轨迹、运行标题和人工门禁的结果为英文；输出卡片的类型改为语言无关的标识（旧运行的卡片照常显示），英文界面的卡片详情不再显示中文类型。

- 服务端不再输出写死的中文：沙箱回合中断与容器退出原因、自动重试与等待名额的时间线提示、节点超时、鉴权未配置、仓库凭据不可用、Codex 登录失效、Live 校验、工作流图与 Agent 能力校验、对话命令提示、公开复审页标题等，都按运行、节点或会话的语言显示；接口错误按界面语言显示（网页请求会带上界面语言）。英文 Agent 在沙箱里自动提交的 commit message、提交被 Live 校验拦下时的提示，以及操作预览页时 `page_*` 工具返回的结果也是英文。运行因 Codex 登录失效而失败时，横幅里的凭据入口在英文运行中同样出现。工具调用的审计摘要改为英文，与其他审计记录一致。节点清单接口不再返回未被使用的中文 `label` / `category`。

- 工作流、导入（工作流 JSON、Agent ZIP、工作区 Agent 包）、工作区变量与凭据、SSH 公钥、平台设置等接口的报错都带错误码，英文界面显示英文；导入失败回滚时，原因同样按界面语言显示。复制或导入工作流时自动生成的名称按界面语言加后缀（英文为「copy」）。审计「按 Run 查看」的结果标注由界面生成。设置接口不再返回中文的 `label` / `unit` 字段，模板接口不再返回 `summary` 字段（界面一直使用自己的文案）。新手引导「从默认基线创建」引用的仓库不存在时，提示与保存工作流时一致。

- 语言为 `en` 的 Agent，沙箱运行时写给它和用户的文字也改为英文：每轮提示词的框架、附件说明、浏览器上传说明、卡住后续跑的提示、`/new` `/compact` `/skill` 命令的回复、桌面工具的说明与结果，以及各编码工具的失败原因（如「与 Agent 的通信已结束」）。中文 Agent 不变。沙箱日志改为英文。升级前创建的沙箱保持中文，重建后生效。

- 英文 Onboarding 和「从默认基线创建」得到的默认工作流，节点提示词与开始、结束标签也改为英文。产物批注标签、批注包预览、新建 Agent 向导生成的模板、版本选择、划选工具条、附件超限提示、审计节点名、新节点默认值等不再固定中文。嵌入预览里 Agent 操作页面时，工具结果恢复显示具体原因（如「已点击」「元素已不在页面上」），并按 Agent 语言显示。英文界面下，启动时缺少必填项会回到填写表单。预置角色包只保留 `server/internal/services/team_embed/` 一份，`./agents/pack.sh --lang en` 可打包英文版。

- Agent 文件里写了不支持的语言时按中文处理，不再导致提示词显示内部键名或平台规则缺失。导入 Agent、工作流时语言不受支持的报错带错误码，按界面语言显示。导入导出 Agent、打包产物、公开复审页等请求也带上界面语言，服务端生成的说明随界面语言显示；带 `If-Match` 的产物保存请求不再丢失界面语言。

- CodeBuddy、Trae、Kimi Code 的服务站点改在「新建模型组」选择平台凭据时设置（CodeBuddy 新增 iOA），使用该模型组的 Agent 都连接这个站点；Agent Studio、新建 Agent 和新手引导不再单独选站点。未设置站点的旧模型组仍沿用 Agent 原有的站点配置，编辑模型组选好站点后即以模型组为准。

- CodeBuddy 的推荐模型改为按站点列出国际站、国内站和 iOA 账号实际可用的模型，修复选了旧列表里的 `deepseek-v3.1` 等模型后对话报 `400 model ... service info not found` 的问题；已保存这类模型的模型组会提示模型不可用，请改选新模型或「工具默认」。Cursor 的模型列表补上 GPT-6.2 Sol / Astra、GPT-6.1 Sol / Terra、GPT-6 Sol / Astra / Luna。

- 修复打开沙箱「电脑」页签时，桌面启动期间先短暂闪出浏览器的后退 / 地址栏 / 「打开」工具栏、随后才换成桌面控制条的问题。从控制台链接直接进入「电脑」时，页签栏也不再先显示「浏览器」。

- 新产生的澄清与复审回复按回合结果标记失败。Agent 正常回复中引用失败提示时，仍显示为正常消息。

- 移除 Agent Studio 的「对话测试」页签；在真实沙箱中验证 Agent 配置请新建 Solo 会话。对应接口 `POST /api/workspace/shared-agent-config/test`、`GET /api/sandboxes/:id/chat`、`GET /api/sandboxes/:id/eventlog` 一并删除。升级后首次启动会回收此前留下的对话测试沙箱及其保存的工作区。沙箱列表中的 Solo 沙箱改标为「Solo」，不再显示为「测试 / 对话测试」。用量统计去掉「Agent Studio」来源，此前对话测试的用量计入工作流；未被使用的 `GET /api/sandboxes/:id/events` 一并删除。

- 侧栏删除的运行或 Solo 会话不会再被一次过期的列表刷新短暂带回；Solo 会话重命名最长 60 字，超出时直接提示，不再被服务端悄悄截断；在「历史执行」里改名的运行，若仍有待处理项，「正在执行」里也同步显示新名字。

- Solo 和仓库常见操作中的错误会按界面语言展示，例如分支名非法、目录名冲突和会话恢复中；启动工作流、分享页发消息和预览页对话抽屉里的同类错误也一样，抽屉不再显示 `csrf` 这类内部代码。这些错误响应的 `message` 和 `error` 字段改为英文诊断文字，界面文案以错误码为准。Solo 和仓库接口的错误全部改用登记过的错误码：仓库凭据错误细分为 `credential_missing`、`credential_token_invalid`、`credential_protocol_mismatch`、`credential_host_mismatch`，英文界面也能看到具体原因；原来一个码表示多种情况的拆开，`reference_not_found` 拆为 `reference_session_not_found`、`reference_artifact_not_found`、`reference_revision_not_found`，`reference_target_invalid` 拆为 `reference_revision_invalid`、`reference_github_invalid`，删除仍在运行的会话返回 `session_close_required`，模型组不存在或已停用返回 `configuration_unavailable`，模型组未绑定返回 `configuration_not_bound`，Agent 模型配置无效返回 `agent_model_configuration_invalid`，访问模型选择返回 `visit_ended` 和 `visit_not_started`。

- 对话中的引导（Steer）图片改为与普通消息相同的小方形缩略图，宽幅截图不再铺满对话列，点击仍可放大。

- 首次引导创建的 Solo 默认带上 `grasp-tool`、`chrome-devtools` 和 `desktop` 三个 MCP，开箱即可操作浏览器和沙箱桌面。`desktop` 需要桌面镜像，在默认镜像上只返回提示；`blender` 仍需在 MCP 页手动快捷添加。已存在的 Solo 不受影响。

- 侧栏「历史执行」里的工作流运行和 Solo 会话都可以右键（触屏长按）打开菜单：重命名、删除，工作流运行另有「工作流视图」。删除前会确认；删除当前打开的运行或会话后回到首页。

- 常规设置改为单列表单。沙箱用量集中显示，配置来源和详细规则可在「参数说明」中查看。滚动时仍可使用底部的保存和重置按钮。

- 修复 Codex 的推理摘要分成多节时，后一节的标题粘在上一段末尾、展开思考后露出 `**` 的问题。需要沙箱运行时更新后生效。

- Agent 回复的过程区重新排版：每个工具调用一行，带图标，读作一句话（如「已读取 SettingsView.vue」「已列出 web 中的文件」），命令直接显示命令本身，进行中的步骤图标按各自的动作循环播放；回复结束后，连续的读文件、搜索和列目录合并为「已探索 N 个文件 · M 次搜索」；成功的调用不再标「完成」，失败的单独标红并展开错误。过程行改为与正文接近的浅色字，思考段也带图标；结束的思考段折成一行，模型给了小标题（Codex 等 OpenAI 推理摘要）时显示小标题，否则显示「已思考」，进行中的思考限制在小窗口内滚动，不再把页面撑满。

- 设置侧栏按「配置」「工作区工具」「活动记录」排列，常规置顶。移除「集成」页，内置 `grasp-tool` 的工具目录迁入帮助中心。

- Agent Studio 的 MCP 配置页重新排版：宽屏下表单限宽居中，每个服务显示为独立卡片，URL 和启动命令输入框有了字段标题，同一行控件高度和字号统一；没有可添加的预设时，「快捷添加」整行隐藏。

- 审计页在宽屏下居中限宽，不再铺满整屏；按 Run 分组的组头加浅底色以区分事件行，节点 ID 与名称相同时不再重复显示；事件时间精确到秒。

- 修复接管沙箱桌面后，交还控制、切走页签或查看器断开时按着的 Alt 等修饰键不松开，之后滚动鼠标会切换桌面的问题。断开连接的部分需要沙箱运行时更新后生效。

- 输入框里的 @ 引用改为嵌在正文中的标签：在哪个位置插入引用，标签就出现在哪里（如分支图标加 `#1412`），发送后消息里也在原位置显示，不再拆成「标签一行、正文一行」。标签作为整体编辑：方向键整体跳过，紧挨着按退格或 Delete 整个删除，选区不会切开标签。复制、剪切后粘贴到任意输入框（包括用已发送消息的复制按钮复制的内容）会恢复引用；已引用过或超出 5 个的保留为普通文字。只带引用不写正文也可以发送。首页、Solo、分享预览、澄清对话和审批修改的输入框都已更新，暗色主题下标签对比度同步提高。

- 重做中英文官网首页，采用白色主题，在首屏呈现部署入口、腾讯云 AGS 接入指南和部署架构。架构图会随屏幕宽度重排，工作方式演示紧接首屏。

- 中英文官网首页在「帮助中心」右侧新增「概念漫画」入口，支持按主题展开章节、搜索、阅读和下载。完整原图通过独立 Release 提供，开发者克隆仓库时只需下载首页配图。

- 概念漫画提供无对白底图包。台词和气泡位置可以在仓库里编辑，官网发布时只重新渲染受影响的篇目和语言。

- 中英文帮助中心首页恢复三本可点击的指南。点击书脊可打开快速开始、配置项索引和故障排查，搜索框下方可直接打开系统架构。

## 5.0.0 — 2026-12-02

> **破坏性升级**：5.0.0 改用数据库账号与安装 ID 隔离，移除静态账号与旧迁移，不支持从 4.x 原地升级。Grasp 与 Gateway 均须使用各自的空数据库和空数据卷全新安装，旧库在启动时会被拒绝；就绪后运行 `grasp-server setup-code` 创建首位管理员。

- Agent 原地打转的判定放宽：连续 16 次（原为 8 次）参数完全相同的工具调用才判定卡住并停止回合。需要沙箱运行时更新后生效。

- 修复 Agent 用浏览器 MCP 切换标签页操作时，用户在沙箱桌面上看不到的问题。Agent 换到另一个标签页时，该页会自动切到前台；用户接管桌面期间不切换。

- 对话消息支持一键复制：悬停 Agent 回复时底栏显示「复制、统计信息、时间」（复制最终答复），悬停用户消息时在气泡下方显示时间和「复制消息」。

- 修复 E2B 沙箱里 Agent 登记预览后、回合一结束预览就变成 `503 preview service unavailable` 的问题。`set_preview` 不再杀掉并重启服务，而是检查服务是否已脱离 Agent 的终端独立运行；还挂在终端里时登记失败，并告诉 Agent 用 `(setsid nohup <命令> … &)` 重新启动。

- 首页顶部的角色不再自动轮换表情，平时保持默认表情，只在悬停、发送、长时间无操作等情况下变化。

- 可以把会话和产物直接拖进聊天输入框来引用。会话可以从侧边栏或会话列表拖，产物可以从聊天消息里的文件卡片或产物列表拖，已发送消息里的引用标签也能再拖一次。拖入的产物固定为卡片上显示的那个版本。Solo、首页、澄清对话和审批修改的输入框都支持拖入；引用当前会话本身、超过 5 个或重复引用时，输入框下方会提示原因。引用接口的 `references[]` 新增可选字段 `revision`，用来指定产物版本，不传时仍引用当前版本。

- E2B 网关支持腾讯云 Agent Sandbox（AGS）：设置 `e2b.dialect: tencent-ags`（或 `SBGW_E2B_DIALECT`），用新增的 `ags.Dockerfile` 与 `prepare-ags-template.py` 把 Grasp 环境镜像预热并发布为沙箱工具。AGS 磁盘最大 20 GiB，桌面模板在 AGS 上的工作区要求为 10 GiB（E2B 仍为 30 GiB）。网关启动引导进程时显式使用根目录作为工作目录，不再依赖 provider 的默认工作目录。

- 修复澄清节点使用 Cursor 时，点击「确认并流转」后 Agent 找不到 `node_complete`、节点失败的问题。

- 对话中的引导（Steer）图片改为与普通消息一致的缩略图，可点击放大；图片和文字左上角显示「引导」角标，只发图片时不再出现空气泡。

- 全新安装版改用数据库账号。通过一次性安装码创建首位管理员，支持账号管理和密码修改。Grasp 与 Gateway 需要各自的空数据库和空数据卷，旧库在启动时会被拒绝。两层沙箱清理都按数据库安装 ID 限定范围，Gateway 自动生成 Docker 和 Kubernetes 工作负载前缀与 E2B 归属标识。

- 修复两个 Grasp 进程同时首次打开 SQLite 数据库时偶发的锁冲突。

- 工作流沙箱沿用 Grasp 安装 ID，纳入状态同步与孤儿清理。已有本版本数据库启动时会补齐 schema。会话令牌仅存哈希，WebSocket 遇到数据库短暂不可用时继续复核。

- 登录与密码修改按来源 IP 及其账号组合限流，避免一个客户端的尝试锁住其他客户端的同一账号。Kubernetes 和 Docker 部署指南补齐了可信代理设置。

- 修复在应用预览页打开产物弹窗时 PDF 无法加载、只显示破损文件图标的问题。

- 配置了浏览器 MCP 的 Solo 会话和支持预览的工作流，Agent 可通过沙箱浏览器选文件、提交并核实页面结果。测试 Agent 根据实际页面操作和断言验收上传，支持 Playwright。云桌面 MCP 新增鼠标移动和可取消的短时等待，截图可选取指定区域。

- Solo 和工作流运行详情顶栏的「更改」入口改用分支图标，悬停时显示名称。

- E2B 明确返回快照仍在保存时，Solo 会提示稍后在原会话重试，并在确认保存完成后更新状态。

- Solo 和工作流聊天的 `@` 与「+」菜单支持引用 GitHub Discussion 和工作区产物。Discussion 可按仓库搜索或粘贴链接引用，支持免登录读取公开讨论、查看采纳答案和楼中回复。产物引用固定发送时的版本，历史消息和 Agent 可读取该版本。手机上输入 `@` 即可从同一行标签直接切换到「讨论」或「产物」，也可继续输入关键词跨类型搜索。

- Solo 对话和工作流运行详情新增「更改」卡片，按仓库查看分支和累计增删行，点击条目打开带语法高亮的逐文件 diff、源码与 Markdown 预览。多个工作区可在文件统计旁切换。输入框上方提供本轮改动入口，沙箱释放后仍可查看最近归档的版本。

- 修复工作区快照偶尔漏掉短时间内发生的等长文件修改。

- Solo 和工作流的工作区快照会记录被 Git 标记为 `assume-unchanged` 的文件改动。

- 工作流的独立沙箱可以继续按运行最初的基线查看累计改动。工作区快照会跳过尚未提交的嵌套仓库，并回收淘汰归档占用的空间。

- 新增内置 SSH 网关（`ssh_gateway.enabled`，默认关闭）：在账号菜单「SSH 公钥」登记公钥后，可以用本地 VS Code / Cursor 的 Remote-SSH 或终端连接任意沙箱（用户名 `sbx-<沙箱 ID>`），E2B、Docker、K8s 方式相同；Solo 会话的所有者只能进入自己的沙箱，其他沙箱只对管理员开放；已暂停的 E2B 沙箱在连接时自动唤醒，有 IDE 连接时不会被空闲回收。部署需要对外开放网关端口（默认 2222）并持久化主机密钥，详见帮助文档「用本地 IDE 连接沙箱」。

- Solo 会话顶栏新增沙箱信息按钮，集中显示沙箱状态、环境类型、自动回收倒计时、最近模型活动和备份，提供停止 / 唤醒 / 恢复和「保持运行」；网关开启时可以从「本地 IDE」选择 VS Code、Cursor、CodeBuddy、Trae（国际版与国内版各一行）、Antigravity 或 Codex 打开沙箱，不需要配置 `~/.ssh/config`。未选择时显示「SSH 连接」；「SSH 连接信息」在弹窗中给出用户名、主机、端口和命令。

- 精简 Solo 沙箱信息面板，将紧凑的 SSH 选择器和浏览器 IDE 放在同一行。自动暂停、保持运行和最近保存按行对齐，仓库、工作目录和最近模型活动可以从「基本信息」展开。

- Solo 沙箱的自动暂停倒计时只显示剩余时间。

- Solo 沙箱面板的停止按钮显示「保存并停止」。

- 移除 Solo 顶栏沙箱信息按钮上的状态圆点。

- 从 Solo 沙箱的「基本信息」查看会话累计 Token 和关联的工作流名称。悬浮在 Token 总数上可查看会话合计和各模型的输入、输出、缓存读和缓存写。

- Solo 沙箱的「基本信息」顶部用紧凑的行展示累计 Token 和工作流，环境和时间信息分组显示。

- Codex 通过 OpenAI 官方 Responses API 使用支持 Fast 的模型时，Solo 可以通过闪电按钮切换加速档位。API 连接仅在确认支持该档位时显示按钮。

- Solo 的 OpenAI 官方 Responses API 连接支持为 GPT-5.6 Terra、GPT-5.6 Luna 和 GPT-5.5 启用 Fast。

- Solo 的 OpenAI 官方 Responses API 连接可为 GPT-5.4、GPT-5.4 mini 等官方支持的模型启用 Fast。关闭 Fast 后，请求会显式选择标准档位，避免沿用项目默认的 Fast 档位。需要更新沙箱运行时。

- 已有 Agent 测试沙箱可保留工作区和会话，原地更新官方 OpenAI Fast 能力。标准档位和 Fast 请求均支持通过沙箱的 `ALL_PROXY` 出网。

- Solo 沙箱的「基本信息」显示任务价值，按工作区配置的模型单价汇总会话用量。悬浮在金额上可查看已计价和未计价的 Token 数。

- Solo 沙箱的「基本信息」展开和收起时使用短过渡，并尊重系统的减少动态效果设置。

- SSH 连接信息弹窗支持用 Tab 和 Shift+Tab 在弹窗内循环，关闭后焦点回到本地 IDE 选择器。

- E2B 沙箱上传方向（文件上传、IDE 同步）的转发速度提升：relay 的 WebSocket 解掩码不再逐字节处理。需要更新 sandbox-gateway 镜像。

- Docker/K8s 沙箱不再在模型回合结束 6 小时后自动保存并释放，开发服务器和后台进程会一直运行，直到手动停止、关闭会话或取消运行；空闲回收和倒计时只用于 E2B。这类会话和运行的侧栏菜单不再显示「永不自动回收」。注意空闲的 Docker/K8s 环境会一直占用 `sandbox.max_sandboxes` 名额。

- 聊天回复和 Markdown 预览中的代码块支持语法高亮，可用右上角的复制按钮复制源码。

- 修复节点排队等待沙箱名额时被取消或超时后失败原因显示为「沙箱容量不足」：现在报告实际原因（运行取消、超时、节点总时限或用户接管）。

- 工作流绑定的任一 HTTPS 仓库 clone 失败时，沙箱现在直接启动失败（与 SSH 仓库一致），不再显示就绪却缺少这个仓库。需要沙箱运行时更新后生效，只影响新创建的沙箱。

- E2B 沙箱启动失败时，错误信息现在附带启动日志的最后 20 行（敏感值已脱敏），例如仓库 clone 的权限错误，不再只显示「E2B bootstrap exited with code 1」。沙箱日志里 `1`、`0` 等短值不再被误替换成 `[redacted]`。需要更新 sandbox-gateway 镜像。

- 接管沙箱浏览器或电脑画面后，可以用 `Ctrl+V` / `⌘V` 粘贴本机文本，在画面里复制后也可继续粘贴沙箱内容。工具栏「剪贴板」支持粘贴到当前窗口、放入沙箱剪贴板，以及用 `Ctrl+Shift+V` 粘贴到电脑沙箱的终端。用 `Ctrl+C` 中断终端任务后仍可直接粘贴本机文本。支持中文、Emoji 和多行内容。需要更新沙箱运行时。

- 从沙箱应用的菜单复制文本后，粘贴快捷键会优先使用远端剪贴板。

- 用键盘打开沙箱应用的菜单并复制后，粘贴快捷键也会使用远端剪贴板。

- 沙箱桌面的普通按键和点击可以在剪贴板状态查询期间继续转发。

- 接管沙箱桌面后立即复制，随后粘贴仍会使用远端内容，即使剪贴板状态查询响应较慢。

- 沙箱桌面的剪贴板探测失败或超时时，只有当次快捷键使用远端剪贴板。下一次快捷键恢复正常选择粘贴来源。

- E2B 和 `gateway` 认证通道的沙箱预览重新支持新标签页直连打开、页面取点、浮动聊天抽屉、Live 和应用分享：为网关配置 `preview.expose.subdomain.base_url`（通配子域名，`production` 下要求 https 且与平台不同根域）后，每个预览获得独立的随机子域名链接。预览策略可按网关单独设置（`sandbox.gateways[*].preview_expose`）。注意：多网关混连且未显式设置 `sandbox.private_endpoints: true` 时，`transport: direct` 的网关会重新下发 IP 直链；子域名链接本身即凭证，不随分享链接过期；更换 `base_url` 后旧链接返回 404，旧的通配 DNS 需在边缘撤掉。

- 重做中英文官网和帮助中心。首页可切换 E2B、Kubernetes、Docker 和通过兼容网关接入的公有云沙箱，展开对应配置，随滚动查看 Solo、应用预览和本地 IDE。列出 8 种编程工具及独立运行时的其他适配。
- 帮助中心可直接打开快速开始、配置项索引和故障排查。目录悬停和键盘聚焦时保持原排版。按配置名搜索可直达字段，手机上可纵向阅读每项的默认值和用途。

- Grasp 和沙箱网关支持 PostgreSQL，可分别通过 `GRASP_DB_DRIVER=postgres` 和 `SBGW_DB_DRIVER=postgres` 启用。SQLite 仍是默认数据库。配置见 [PostgreSQL 部署](CONFIGURATION.md#使用-postgresql)。

## 4.0.4 — 2026-11-24

- 对话回复、产物预览和节点输出里的 ` ```mermaid ` 代码块现在绘制成图，跟随深色/浅色主题切换重绘；流式输出时代码块闭合后才出图，语法错误时保留源码。过宽的图不再缩到看不清，改为在卡片内横向滚动；同时加深了图中连线与节点边框颜色，方案页的图也随之更清晰。

## 4.0.3 — 2026-11-24

- 修复 Cursor 运行中引导（Steer）在 Agent 执行较慢的工具时被判失败、随即打断当前回合并显示「已停止」：引导现在一直等到 Cursor 并入或本轮结束；Agent 退回或投递失败的消息排在当前回合之后、本轮结束后发送，不再打断；队列里的消息显示「引导中」和「本轮结束后处理」。只有不支持引导的 Agent 仍会先中断再发送。

- 修复 Cursor 回合被打断后 SDK 清理后台进程时抛出的异常使 Cursor 桥接进程退出、紧接着的回合以空回复结束且消息丢失：这类 SDK 内部异常不再结束进程；Agent 进程在回合中意外退出时，这一轮显示失败和原因，可直接重试这条消息。需要沙箱运行时更新后生效。

- Docker 网关创建的沙箱默认不再限制 CPU 与内存（不加 `--cpus`/`--memory`），多个沙箱共享宿主资源；需要限制时在 `docker.resources.default` 中配置，`resources.max` 仍约束显式请求。Grasp 设置页的内存覆盖不为 `0` 时仍会生效。需要更新 sandbox-gateway 镜像。

## 4.0.2 — 2026-11-24

- 升级 `gorilla/websocket` 修复 GO-2026-6278：Grasp、sandbox-gateway 和沙箱运行时作为 WebSocket 客户端时，掩码密钥改用安全随机数生成。

- 彻底修复 Cursor 工作流节点和 Solo 回合报 `already has active run`：沙箱重开 Agent（切换模型、MCP 变化、上下文交接重启等）时，先让旧 Cursor 进程正常释放运行再结束它，不再直接强杀；被强杀或崩溃残留的活动运行，会在下一次发送时自动过期后重发，不再一直卡住同一个 Agent。需要沙箱运行时更新后生效。

- 修复工作流 Chat、审批热修改和 Solo 在沙箱与 Agent 启动期间排队消息的 Steer 按钮延迟出现：Agent 连上后立即推送能力，连接中在 Steer 位置显示等待状态，不再与「不支持引导」混淆。无需更新沙箱运行时。

- 收紧移动端对话输入框的两行提示行高，并让工具与思考行沿用桌面的 20px 行高，避免移动端时间线纵向间距被触屏点击高度拉大。

## 4.0.1 — 2026-11-23

- 修复 `grasp doctor --run-demo` 绕过 Grasp 创建沙箱导致的误报，并让 release smoke 在启动前预拉 sandbox 镜像；gateway 在沙箱启动失败时现在报告退出码和末尾日志。

## 4.0.0 — 2026-11-23

- 修复 Cursor 常驻 SDK 在首次注入 MCP 时重启 Agent 造成 `already has active run` 的 Solo 回合失败：Cursor 等待首次连接后再启动，桥接关闭时等待 Agent 释放。需要沙箱运行时更新后生效。

- 应用预览接口改为单一对象：节点预览改为 `GET /api/runs/:id/nodes/:nodeId/preview`，返回 `{"preview": ... | null}`；Solo 资源和公开分享预览也改为 `preview` 字段，不再返回 `ports` 列表。旧数据库升级时按节点和沙箱都只保留最新一条预览登记。

- 取消、超时或失败的回合带回的 token 用量统一标为部分用量（对齐 t3code），覆盖 DeepSeek Harness、Grok、Antigravity、DevEco、OpenClaw、Claude Code、CodeBuddy、Gemini、Pi 和 OpenCode；同一操作之后的最终用量可以替换它。token 数值不变。

- 聊天时间线里的思考过程改用脑部线稿，工具完成状态改用圆环勾选，折叠后的状态行在小尺寸下更清晰。

- 排队消息的「立即引导」按钮改用更明确的转向箭头图标，并在悬停或键盘聚焦时播放一次路径转入动效；减弱动态效果时保持静态图标。

- 应用预览每个沙箱只保留一个活动 Preview。再次调用 `set_preview` 会替换当前预览，预览界面和公开分享页不再提供多端口切换标签。

- 修复状态栏「执行中」把环境仍开着但空闲的 Solo 会话也算进去的问题：现在只统计启动中或正在执行回合的 Solo 会话。

- 移除首页背景粒子网络动画。Dashboard 不再创建粒子画布和持续的 `requestAnimationFrame` 循环，首页内容、角色、工作流和 Solo 交互保持原有入口。

- 沙箱列表页重新整理为带运行概览、状态筛选和分层操作的管理台布局，保留详情、控制台、停止、销毁和空闲回收行为，并适配移动端。

- 沙箱列表页改为连续的边框优先布局：统计指标、状态筛选和数据表格不再各自套独立容器，减少页面分隔感并保持信息层级。

- 沙箱列表页进一步收敛线条密度：移除指标区、筛选区和表格外框的多余分隔线，只保留表头和数据行所需的边界。

- 沙箱列表页补回单一内容边界：统计、筛选和表格共享一块工作区容器，内部保持低密度留白。

- 沙箱列表页将整块工作区边界细化为“概览区 + 列表区”的连续框架，保留整页归属感并让表格操作区域更聚焦。

- 沙箱列表页的状态筛选改用共享 `SlidingTabs` 组件，移除选中胶囊背景并收紧列表区顶部留白。

- 沙箱列表页状态筛选补回轻量底部 accent 线，让 tab 选中态更明确，同时保持低密度布局。

- 沙箱列表页状态筛选调整为分段式 `SlidingTabs`，使用灰色轨道和白色选中项，统一项目内 tab 视觉。

- 沙箱列表页在概览区与状态 tab 之间补充小间距，让分段控件与上方内容保持清晰层次。

- 沙箱列表页进一步增加状态 tab 上方留白，使分段轨道与概览区的边界更舒展。

- 设置页只保留一个并发数字「最大同时运行沙箱数」（`sandbox.max_sandboxes`，默认 15）：它同时是 workflow 的并发运行上限，超出的运行排队等待。「最大并发运行数」设置项、`engine.max_concurrent_runs` 配置和 `GRASP_MAX_RUNS` 环境变量已移除，设置了它们的部署不再生效；默认并发运行上限随之从 5 变为 15。工作流节点创建沙箱时如果沙箱已满，会在执行日志里提示「等待沙箱名额」并等到有名额后继续，不再直接失败。`GET /api/stats/dashboard` 已移除。

- 设置里的仓库页面调整为工作台式布局：统计卡片自动填充可用宽度，仓库卡片补充来源、分支和最近使用状态，并突出「开始 Solo」操作。

- 首页角色改为 A 方案的多表情连续动画：会依次做出待机、开心、大笑、惊讶、困倦、生气、担心、思考、挥手、跳跃、奔跑和探头，切换表情时像眨眼一样先闭上再弹开新表情，不再出现两张脸叠在一起的灰影；悬停时挥手，输入时专注，提交时跳跃。侧边栏图标和 Page Harness CoCo 工具栏里的角色也会轮换开心、惊讶、眨眼、困倦等表情。角色轮廓（含 Logo、favicon 和桌面图标）从直线改为圆润的曲线和浅波浪下摆，Logo 也加上了 A 方案的尾巴并换成更细的描边，深色底上尾巴带白边也能看清；横幅 PNG、`favicon.ico` 和 `yume-mark.png` 已重新导出。表情特效改用项目主色 #7B61FF，嘴巴内部为白色，和黑白灰的角色配色一致。

- 桌面启动页的吉祥物改为连续动作角色动画（造型与 Logo 一致：曲线轮廓、新尾巴、白色张嘴）：保留原有气泡、时钟和应用布局，角色会在待机、开心、惊讶、困倦、思考、挥手、跳跃、奔跑和探头等状态之间平滑过渡，并支持悬停、点击和键盘触发互动。

- 平台内置 MCP `artifact-store` 改名为 `grasp-tool`，Agent 看到的工具名随之变为 `mcp__grasp-tool__*`（Codex 下为 `mcp__grasp_tool`），Agent Studio 中显示为「Grasp Tool」。不兼容旧名：Agent 的 MCP 配置里仍写 `artifact-store` 的条目需改为 `grasp-tool`，否则不会收到产物约定、无法写入产物；AGENTS.md 或 skill 里写死的旧工具名也需同步修改。`GRASP_ARTIFACT_URL` / `GRASP_ARTIFACT_TOKEN` 不变。

- Cursor 改用官方 `@cursor/sdk` 运行，Agent 进程常驻：回合进行中可以「立即引导」，停止的回合保留已产生的 token 用量，切换模型、思考强度或速度档位后接回原会话。模型列表改为基础模型，思考强度和 Fast 单独选择，不再是 `gpt-5.5-high-fast` 这类组合名。**不兼容变更**：旧模型 id 不迁移，升级后请在 Cursor 的模型配置里重新选择模型；还用旧 id 的会话会报「Cursor 不提供模型」。Claude 的 thinking 与非 thinking 合并为同一个模型，按 Cursor 默认开启思考。没选思考强度时按 Cursor 自己的默认强度运行，部分模型的默认组合是 Max 模式（1M 上下文）。Cursor 不再加载插件、团队与 MDM 配置，`~/.cursor/mcp.json` 照常生效。需要新的沙箱镜像（`IMAGE_LEVEL` 3）和运行时更新后生效。

- 停止 Claude Code 的回合后，用量统计不再把同一条模型回复重复计入：此前一条回复同时包含文字和工具调用时，输入和缓存 token 会按内容块数翻倍。需要沙箱运行时更新后生效。

- Grok 和 Antigravity 的回合开始显示 token 用量，停止的回合也保留已产生的用量。Antigravity 改用常驻会话（`agy acp`），能看到工具调用和权限请求、接回原会话，模型和思考强度按会话设置；`agy` 返回执行错误时回合标为失败，不再当作正常回复。需要 `agy` 1.5 及以上和沙箱运行时更新后生效。

- Agent 会话更稳：
  - 停止或看门狗中断回合后，平台会等 Agent 真正停下再发送下一条消息；Agent 15 秒内不响应中断时重启它，并接回原会话。
  - 沙箱后端重启后，Agent 接回重启前的会话。
  - 凭据、模型连接或 MCP 配置变化后，Agent 在下一轮前重启以加载新配置，并接回原会话。
  - Codex 和 OpenCode 派生的子 Agent 仍在运行时，回合不会提前结束，工作流节点也不会提前判定完成。
  - 工作流对话需要在新会话里补发对话记录时（沙箱重建、原会话接不回、`/compact`），记录按约 12000 token 的预算挑选：优先保留最新的用户消息、最新的 Agent 回复和最初的需求，再从新到旧补充其余记录。放不下的记录会注明条数和编号。记录会标明只作参考、不是新指令。上一次补发没能确认送达时，会先开新会话再补发，避免 Agent 看到重复的历史。

- DeepSeek Harness、Kimi Code 和 Trae 也能继续原来的会话：Agent 进程意外退出、沙箱休眠恢复后重建或切换模型设置时，Agent 仍记得之前的对话，不再从空白会话开始。需要沙箱运行时更新后生效。

- 自托管沙箱的 `AGENT_PROVIDER=cursor_acp` / `claude_code_acp` / `codebuddy_acp` 改为 `cursor` / `claude_code` / `codebuddy` 的别名：已部署的配置继续使用原来的 CLI 和配置目录，新配置请直接写不带 `_acp` 的名称。平台创建的沙箱从未使用这些取值，不受影响。沙箱环境变量 `ACP_CODEBUDDY_REGION` 同时移除，CodeBuddy 区域请用服务端的 `GRASP_CODEBUDDY_REGION` 或官方变量 `CODEBUDDY_INTERNET_ENVIRONMENT`。

- 切换模型、思考强度或速度档位后，Codex 和 Claude Code 等编码工具会继续原来的会话，Agent 记得之前的对话和工作，不用再补发截断的聊天记录。常驻的 Agent 进程意外退出时自动重启并接回原会话，排队消息继续执行。沙箱休眠恢复后，或进程运行超过 6 小时（`SANDBOX_AGENT_MAX_AGE`），会在下一轮开始前重建 Agent 进程。接不回原会话时，平台照旧补发对话记录。Claude Code 同一会话的后续回合不再把之前回合的用量重复计入。需要沙箱运行时更新后生效。

- Agent 回合进行中可以「立即引导」：在 Solo、Agent Studio、工作流澄清 / 复审 / 审批和访客分享链接的排队消息上点闪电按钮，消息直接进入正在进行的回合，Agent 接着当前工作处理，不用等这一轮结束。Codex、Claude Code、CodeBuddy、OpenCode 和 Pi 原生支持；其他 Agent 会先停下当前回合，再把这条消息作为下一轮发送。引导内容显示在对话中，也会保留在历史记录和上下文里；只带附件的引导会列出附件名。Codex 改为常驻 `app-server` 运行，OpenCode 改为常驻 `opencode serve`，Pi 改为常驻 `pi --mode rpc`，需要沙箱运行时更新后生效。

- 不支持原生「立即引导」的 Agent 不再显示排队消息上的 steer 按钮；Solo、Agent Studio、工作流对话、审批和访客会话按当前沙箱会话能力更新显示。

- Agent 对话中的「Steer」引导气泡与普通用户气泡统一尺寸和圆角，中文前缀显示为「引导」，支持 Markdown、Markdown 图片和图片附件预览。

- 移动端对话页的导航按钮移到顶部标题栏左侧，不再浮在输入框上；输入框的发送和停止按钮在窄屏上保持同一行，Solo 输入框在移动端不再显示「停止环境」（可在导航抽屉里长按 Solo 会话停止）。

- 修复已结束的 Agent 回合中「引导」气泡显示在耗时汇总下方的问题，现在会先显示引导，再显示回合耗时和回复内容。

- 修复对话中行首的 `#1304` 这类 issue / PR 编号被显示成粗体大标题、`#` 被吞掉的问题。Codex 工具行里的命令和文件路径不再被逐词首字母大写（如 `/Bin/Bash -Lc 'Gh Pr View'`），按原样显示。

- 回复下方的时间和「统计信息」改为显示完成时间，不再显示开始时间。用时达到 1 小时或跨天的回复会额外显示「开始时间」。

- 修复 Solo 沙箱暂停后切换到该会话时右侧资源面板一片空白的问题。上次停在「应用」预览、但当前没有可用预览时，面板会回到资源主页，打开 IDE、终端等即可看到暂停提示和恢复按钮。

- 移动端对话左侧的定位条支持按住切换：按住会弹出提问列表，手指上下滑动可切换高亮的提问并预览回复，松手后跳转到该提问。快速轻点仍然直接跳转。

- 打开云电脑或沙箱浏览器预览时只连接画面，不再把某个 Chromium 窗口提到最前、取消最小化或最大化、拉伸铺满。桌面上原来的窗口布局保持不变；只有进入点选元素时才会调整浏览器窗口。

- 云电脑上 Agent 还在运行时接管电脑（点「接管」或点击画面），会先弹窗确认，提示接管期间 Agent 的键鼠操作会被拒绝；取消后保持仅观看。Agent 空闲时直接接管。

- 桌面镜像的沙箱只显示「电脑」，不再同时显示「浏览器」。修复沙箱启动期间打开资源面板时检测不到桌面、启动完成后也不出现「电脑」的问题：Agent 连上后会自动重新检测，检测失败时每 3 秒重试。已打开的「浏览器」标签会换成「电脑」，打开预览和聊天里的 localhost 链接也在「电脑」里打开。沙箱控制台同样适用。

- 修复移动端模型选择器列表无法滑动、看不到下方模型的问题。触屏设备打开选择器时不再自动弹出键盘，面板高度不超出屏幕可见区域。Agent、项目等其他 Solo 选择器同样适用。

- 侧栏「历史执行」标题整行改为折叠开关：点图标、文字或箭头都只折叠或展开列表，不再跳转到运行记录页。运行记录页移到「设置 › 工作区工具」，排在「看板」后面，从设置进入时保留设置侧栏。

- E2B 沙箱运行期间持续把内存还给主机：沙箱内常驻服务把页面缓存压在约 512 MiB，并整理碎片化的空闲内存。它与下文模型回合结束后的空闲清理（`sandbox.memory_trim_*`）同时生效，互不替代。实测客户机已用约 1.5 GiB 的 16 GiB 沙箱，写读 3 GiB 文件后主机占用 30 秒内从 6.2 GiB 回落到 3.4 GiB。不动进程内存，重复读同一批文件时可能多读几次磁盘。可用 `GRASP_MEMORY_CAP_MIB` 调整（`0` 关闭）；Docker/K8s 不执行。运行中的沙箱在服务端推送新运行时包后生效。

- 修复 Codex 对话在模型连接重试期间被提前终止的问题。连接恢复后可以继续当前回合，重试耗尽时会显示最终错误。

- 云电脑和沙箱浏览器预览支持声音。预览工具栏、控制台工具栏和「电脑」底栏新增喇叭按钮，点击后播放沙箱桌面里 Chromium 和桌面应用发出的声音，再点一次关闭。需要沙箱镜像带 `pulseaudio`（新镜像已预装），旧镜像点击后会提示声音不可用。公开分享链接暂不提供声音。

- 模型选择按钮省略分组名，展开菜单可查看分组。

- Agent 对话支持 `/` 命令，适用于 Solo、工作流澄清、复审和审批预览、Agent Studio、沙箱控制台及独立访客对话。`/new`（也可输入 `/new chat`）在当前工作区开启新对话，旧消息仍可查看，聊天记录中显示分隔线。`/compact` 用限长的历史摘录继续当前任务，并显示压缩状态。`/skill <名称> [任务]` 为本轮选用 Agent 或共享 Agent 已配置的 skill，消息里显示所选技能。斜杠菜单带图标、中文标题和键盘选中状态，可读取已配置技能的入口提供技能列表。

- 修复云电脑底栏的「我的电脑」图标点击无响应的问题。点击后会在当前 Chromium 实例中打开启动台窗口。

- 侧栏「历史执行」中，已取消的工作流运行和 Solo 会话统一使用灰色圆角停止方块。

- 侧栏「历史执行」里点开已结束的运行，进入只读对话（最后一个节点，之前的节点折叠在上方，底部显示运行结果），不再进入画布。右键（触屏长按）工作流运行可选「工作流视图」打开画布。

- Token 用量改为按每轮实际使用的模型统计。修复 Solo 对话（Codex 等不在用量里上报模型名的编码工具）全部记成「未知模型」，以及在对话中切换到其他模型后用量仍记到主模型上的问题。分享预览中访客对话消耗的 Token 现在也计入统计，记到对应的 Solo 会话或工作流节点，访客回复的统计信息也会显示所用模型。删除工作流、运行或 Solo 会话不会影响已记录的用量。已经记下的历史用量不会改写；服务端升级后即生效。

- 开启 Fast 时，闪电按图标原色自上而下填满，关闭时反向收回。点击恢复时，箭头绕中心顺时针旋转一圈。开启减弱动态效果后，图标直接显示最终状态。

- 支持 `max` 的模型默认使用该推理强度，思考强度弹层的恢复按钮也会回到 `max`。手动选择的 `ultra` 或其他可用档位仍会保留。

- Fast 开关使用透明底色，关闭时显示灰色描边闪电，开启时显示实心闪电。

- 「电脑」页签在桌面画面出来之前显示加载动画和「桌面启动中…」，不再整块空白；沙箱还没就绪时也显示加载提示。

- 简化沙箱空闲回收（[#1285](https://github.com/cocofhu/grasp/issues/1285)）：
  - 默认空闲 **6 小时**（`sandbox.idle_ttl_minutes: 360`）后回收，只从模型回合结束且没有排队请求时开始计时，计时持久化，平台重启后继续有效。
  - 不再扫描沙箱内的进程、终端和后台命令；打开页面、IDE、预览和终端也不再延长计时。回合结束后遗留的开发服务器或后台命令会随环境在到期后保存并释放。
  - 侧栏「正在执行」的会话和运行右键菜单新增「永不自动回收」开关，位于「停止环境」上方；取消勾选后重新计时，手动停止、取消运行和关闭会话不受影响。

- 侧栏右键菜单的「永不自动回收」显示无穷符号，开启时在右侧显示勾选标记。

- E2B 沙箱空闲时自动把内存还给主机：模型回合结束 10 分钟后清理沙箱页面缓存并整理内存碎片，之后每 30 分钟、缓存超过 1 GiB 才再次清理。实测一台 8 GiB 沙箱的主机占用从 7.9 GiB 降到 4.6 GiB。不丢数据、不中断进程，下一次读盘第一次会稍慢。可用 `sandbox.memory_trim_idle_minutes`（负数关闭）、`memory_trim_interval_minutes`、`memory_trim_min_cache_mb` 调整；Docker/K8s 不执行。

- 放大模型选择器中的思考强度闪电图标，并为支持加速的 Codex 官方模型新增独立 Fast 开关。Fast 与思考强度分别设置，提示用量增加；选择会随 Solo 会话、工作流对话及预览保存和恢复，并在下一轮生效。

- Codex 模型选择新增 GPT-6.2 Sol、GPT-6.2 Astra 和 GPT-6.1 Terra，同步各模型的上下文窗口与推理档位。

- 沙箱镜像不再安装任何 MongoDB 工具（`mongocli`、`mongosh`、`mongodump` 等 `mongodb-database-tools`），构建时不再访问 MongoDB 的 apt 源和 `fastdl.mongodb.org`。需要时可在沙箱内自行安装。

- 桌面沙箱镜像构建时，Blender、Godot、draw.io 和 3D Slicer 的下载在连接中途断开后也会自动重试；Slicer 安装包会断点续传，不再因网络抖动导致构建失败。

- 沙箱镜像改由 sandbox-gateway 统一决定，Grasp 不再配置镜像（破坏性变更）：
  - 删除 `sandbox.image`、`sandbox.images.*`、`GRASP_SANDBOX_IMAGE` 和 `GRASP_SANDBOX_IMAGE_<BACKEND>`。仍配置时启动打印 warning 并忽略，不会启动失败。请把镜像迁到网关：Docker/K8s 用 `image` 或 `profiles`，E2B 用 `defaultTemplate` 或 `templates`，然后从 Grasp 配置中删除。
  - Grasp 创建沙箱时不再传镜像，只在命名网关连接配置了 `profile` 时传环境名。不再支持按编码工具使用不同镜像；所有编码工具共用网关的同一环境，切换模型分组或编码工具时也不再因镜像不同而拒绝原地切换。
  - 网关新增 `GET /api/v1/capabilities`，返回默认镜像（`defaultImage`）、`profiles`、驱动、端口和停止/磁盘语义，使用 v1 鉴权，未配置 API key 的本地网关也可调用；`GET /api/v2/info` 同样返回 `defaultImage`。Grasp 启动日志和 `doctor` 会显示网关的镜像；对接旧版网关时自动回退到 `/api/v2/info`。
  - 升级顺序：先升级网关，再升级 Grasp。网关必须与本版本一起升级：3.3.0 的网关不识别 `SBGW_DOCKER_IMAGE`，新版 Grasp 配旧网关时沙箱会退回网关内置的 `universal-sandbox:local` 而无法创建。

- 桌面镜像换上 Grasp 外观：启动台改为浏览器新标签页（地址栏不再显示 127.0.0.1），页面带 Grasp 吉祥物、时钟和应用图标；Dock 图标不再空白，「我的电脑」用 Grasp 标志，浏览器窗口归到浏览器图标下；紫色壁纸、半透明圆角 Dock 和窗口阴影；ParaView、3D Slicer 显示真实图标。
- 桌面镜像新增「电脑」页签：桌面画面以圆角卡片居中显示，画面下方的控制胶囊显示谁在控制、Agent 是否在运行，并提供取点、全屏、接管 / 交还；原来的「浏览器」页签保持不变。舞台和沙箱控制台的页签放大；「浏览器」「应用预览」资源卡片换成各自的插画（取点标注的网页 / 运行中的应用），不再共用一个地球图标。
- 新增「云桌面」镜像，并统一 MCP 配置入口（破坏性变更）：
  - 删除沙箱环境变量 `VNC_PREVIEW` 和 `BROWSER_MCP`，代码不再读取；初始化向导和设置里对应的两个开关一并移除，能力接口去掉 `preview.enableEnv`。沙箱现在始终启动预览栈（Xvfb + Chromium + x11vnc + `grasp-desktop vnc-ws`），每个沙箱常驻内存约增加 430 MiB（实测 PSS：Chromium 360、Xvfb 61、x11vnc 13，另加 vnc-ws 转发进程），与直连预览共存。
  - 所有 MCP 只通过 Agent 的 MCP 配置生效：共享 Agent 为底，单个 Agent 可同名覆盖。新工作区初始化时，共享 Agent 默认带浏览器 MCP（`chrome-devtools`）。**已有工作区不会自动迁移**：升级后请在共享 Agent 的 MCP 页签点「快捷添加 → 浏览器」，否则 Agent 不再有浏览器工具。
  - MCP 页签新增快捷添加：浏览器、桌面控制、Blender、产物存储。
  - 新增桌面镜像 `ghcr.io/cocofhu/universal-sandbox:<版本>-desktop`（滚动 tag `desktop`）：在默认镜像上叠加 Openbox 桌面、底部 Dock、启动台、中文输入法，以及 Blender、GIMP、Inkscape、Kdenlive、FreeCAD、KiCad、QGIS、Godot、draw.io、3D Slicer 等应用。默认镜像不变。桌面镜像在「浏览器」旁多一个「电脑」页签，显示当前由谁控制、Agent 是否在操作。桌面预览栈常驻内存约 680 MiB（实测 PSS，不含打开的应用），建议沙箱规格不低于 4 vCPU / 8 GiB 内存 / 30 GiB 磁盘。
  - 桌面 MCP（截图、窗口与应用列表、点击、输入、按键、启动应用）和 Blender 官方 MCP 需在 MCP 页签快捷添加，不会自动注册。
  - 用户在「电脑」里接管画面时，Agent 的桌面键鼠操作会被拒绝并提示「用户正在控制」，截图与列表照常可用；归还、离开页面或 30 秒未续期后自动交还 Agent。Blender MCP 不受影响。只有登录且有权访问该沙箱的用户可以接管，公开分享链接不能。
  - E2B：`prepare-template.py --desktop` 可构建并校验桌面模板，`gateway.example.yaml` 增加桌面模板示例，部署文档附验收清单。

- 修复页面空闲时 CPU 占用高的问题：侧边栏小猫标志之前一直在循环摇摆、呼吸、眨眼，浏览器每秒要重绘 60 次，任何页面开着都会占用大量 CPU/GPU。现在小猫平时静止，只在鼠标悬停时循环动画，每隔 8–14 秒做一次张望或歪头并眨眼；空闲标签页的 CPU 占用约降低 90%。

- 修复工作流自动过程（无人接管的自动执行）的回复统计信息显示「未提供」：现在显示该次执行的 Agent、编码工具、模型、用时和 Token 用量。收件箱里正在观看的自动过程、刷新后的历史记录、运行详情页和接管后的开场消息都会显示；历史记录里早先节点的澄清、复审对话也会显示每条回复的统计。升级前已结束的执行没有记录 Agent、编码工具和模型，这三项仍显示「未提供」。

- 移除 worktree 部署镜像和本地执行模式（破坏性变更）：不再发布 `ghcr.io/cocofhu/grasp-worktree`，`GRASP_EXECUTION_MODE`、`GRASP_WORKTREE_ROOT`、`GRASP_WORKTREE_BACKEND` 不再生效，Agent 只在沙箱中运行。设置接口去掉 `execution_mode`，设置页去掉「执行方式」。使用 worktree 镜像的部署需改用 `ghcr.io/cocofhu/grasp` 并配置沙箱网关；`server.mcp_advertise` 默认值统一为 `http://host.docker.internal:<port>`。

- Solo 会话里 Agent 提出的选择题和表单改为与工作流对话相同的卡片：一次一题、带进度和「上一题 / 下一个」、整行选项、「采用推荐」，不再把所有题目挤成一排小标签。与工作流一样，「其他」需要勾选后填写的内容才会随答案发送。

- 移除「工作区助手」「助手设置」「外部 MCP」「通知策略」「Channel 接入」「定时任务」和 Agent 记忆，产品聚焦云端 Agent 与工作流（破坏性变更）：
  - 删除助手对话页、助手设置页、外部 MCP 页、通知策略页、Channel 接入页、定时任务页和 Agent Studio 的「数据」标签页，以及 `/api/workspace/pm-leader`、`/api/workspace/pm/*`、`/api/workspace/external-mcp*`、`/api/workspace/channels*`、`/api/workspace/cron-jobs*`、`/api/workspace/notify-receipts`、`/api/workflows/:id/notify-policy`、Agent 的 `memories`/`threads`/`cron-jobs` 接口，以及 `/mcp/pm/*`、`/mcp/workspace*`、`/mcp/memory-store`、`/mcp/context-store`、`/mcp/task-scheduler`。已签发的工作区 MCP Key 随之失效。
  - QQ / 企业微信 / 飞书 / 钉钉渠道不再收发消息，运行等待人工、失败或完成时不再外发通知。站内通知不受影响。
  - 工作区和工作流去掉 `notifyPolicy`，工作流默认设置去掉通知与「门禁自动调用助手」（`gateAuto`），运行触发方式去掉 `pm_mcp`。Agent 配置里已删除的平台 MCP（`memory-store`、`context-store`、`task-scheduler`、`pm-*`）不再注入。
  - 「创建团队」只创建工程师，不再创建 PM，也不再选择仓库或填写背景。内置角色包去掉 `PMAgent`。
  - 旧地址 `/assistant`、`/settings/assistant`、`/settings/external-mcp`、`/settings/channels`、`/settings/schedules`、`/settings/notification-policy` 会回到首页。
  - 升级后首次启动会清理数据库：删除上述功能的旧列与旧表（含渠道、Agent 会话、记忆、定时任务和通知回执），销毁遗留的 Agent 会话沙箱，并把旧取值改为新名字——审计调用者 `pm` 改为 `member`，历史运行的触发方式 `pm_mcp` 改为 `api`。
  - 工作区助手和 Agent 会话产生的 Token 用量记录（来源 `pm`、`chat`）随之删除。接口去掉 `pmTokens`、`pmTotal` 和 `source=pm`。

- 修复首页输入框弹出位置：「+」菜单现在出现在「+」按钮正下方，@ 引用面板像 IDE 补全一样在输入的 @ 旁边弹出（下方放不下时改到上方），不再落到整个输入框下面（手机端之前会离按钮很远或被键盘挡住）；窄屏下引用面板的标签不再折行。

- 修复产物、通知、Agent、沙箱、设置等设置式页面里，内层列表滚动区在 Chromium 121 及以上版本显示带箭头的原生宽滚动条的问题，恢复为 4px、悬停才显示的细滚动条。

- 修复首页输入框加了一行图片附件（带文件名和大小）后整列出现滚动条的问题：底部留白现在和顶部留白一样，会先收缩再滚动；没有附件时的布局不变（#800 复发）。

- Solo 会话启动沙箱时的进度改为与工作流节点启动相同的样式（启动沙箱 / 准备工作区 / 连接 Agent，显示已用时间），并按沙箱的真实状态推进，不再按固定时间自动跳到下一步。

- 修复工作流对话的沙箱在空闲回收后恢复、或平台重启后重连时丢失所选模型的问题。之前回复信息里的「模型」会显示 Not reported，Token 统计也会把这部分用量记成「未知模型」（E2B 沙箱上尤其明显）。修复后会读取沙箱实际使用的模型。已经记下的历史用量不会改写。

- 优化通知页「全部已读」按钮：桌面端高度更紧凑并与筛选标签对齐（手机端保留 44px 触控高度）；没有未读时按钮悬停不再变色。

- 修复 Solo 会话输出超长回复时，切到别的会话再切回会把已输出内容重新逐段“播放”一遍、页面卡顿很久的问题；切回后直接显示已输出的内容，只有新内容继续流式输出。
- E2B 保存、恢复和备份淘汰改用官方接口，不再要求自建 provider 的私有快照状态接口。默认保留一份使用原生暂停，保留多份使用独立快照；恢复和删除失败保留重试记录，计算容量与磁盘清理状态分开处理。现有空闲时长、容量和 `solo_backup.keep` 配置不变。

- 沙箱回收与容量统一：所有用途及 Docker/Kubernetes/E2B 共用空闲时长（默认 6 小时）和同时运行上限（默认 15）。空闲后先保存再释放资源，等待人工的工作流可回收并在回复时恢复；运行任务不被空闲策略中断。Docker/K8s 保存工作区并删除容器/PVC，E2B 保存完整快照。备份共用 `solo_backup.keep`（默认 1），只恢复最新成功版本，移除运行中定时备份、版本选择及分类 TTL/上限/手动续期。取消运行清理全部恢复点；清理失败持久重试。自建 E2B 需先升级支持快照持久化确认和引用安全回收的 provider。

- 移除「需求草稿」和「工作区共享变量」功能，产品聚焦云端 Agent 与工作流（破坏性变更）：
  - 需求草稿：删除设置里的页面、`/api/workspace/requirement-drafts` 接口、工作区助手的 `pm-prd-manager` MCP，以及 output 节点的「自动写入遗留需求草稿」开关。已保存的 `pm-prd-manager` 选择会被自动忽略。
  - 工作区共享变量：删除设置里的页面、`GET/PUT /api/workspace` 中的 `variables` 字段，以及工作流设置里的「继承工作区共享变量」开关。工作流运行不再注入工作区变量，只使用工作流自己的「默认变量」和画布变量；原先依赖工作区变量的工作流，请把变量补到工作流的默认变量里。
  - 旧地址 `/requirements`、`/settings/variables` 会回到首页。数据库中已有的需求草稿和工作区变量数据保留但不再使用。

- 修复 Agent 在 E2B 等远端沙箱中用 `send_file`、`upload_file_artifact` 发送或导入文件时总是失败、提示 `argv[2]: shell argument contains disallowed characters` 的问题。zip 等任意类型的文件现在都能直接发给用户，文件名含中文、空格或括号也可以。导出范围不变，仍只允许工作区和 `/tmp` 内的普通文件。

- 新创建的 Solo Agent 默认可以读取全部产物（`list_artifacts` / `read_artifact`），不用再到能力页手动勾选「全部产物」。已有的 Solo Agent 不变，需要的话请手动勾选。

- Solo 会话的沙箱暂停后直接发消息，服务端会等沙箱里的会话服务真正可用后再发送，不再在端口刚能连通时就开始；唤醒偶尔失败（如恢复较慢导致超时）会自动重试最多 3 次，不再让这条消息直接失败。

- Solo 会话的 E2B 沙箱因长时间空闲自动暂停后，「停止环境」按钮会原位变为「恢复环境」，浏览器/终端/IDE 标签页显示暂停提示和恢复按钮；直接发消息也会自动恢复。新增接口 `POST /api/solo/sessions/:id/wake`，会话详情的 `sandbox.paused` 表示沙箱已暂停。工作流对话在沙箱失联时不再误报模型切换失败、也不回滚所选模型；右侧终端/IDE/浏览器面板在沙箱重建后自动重连。

- Solo / 沙箱对话在输出一部分内容后连接意外断开时，保留已收到的回复并明确标记本轮失败，不再把未完成的回合显示为成功；正常完成后关闭连接和主动取消仍按原有逻辑处理。

- E2B 模板构建支持用 `--min-free-disk-mb` 向 provider 申请构建后的可用磁盘空间；仍以临时沙箱实测容量为准，空间不足时不输出可发布模板配置。

- 修改 `auth.users` 中账号的 `password_hash` 后，该账号用旧密码登录的会话随即失效；此前旧会话要到原定到期时间才失效。升级后所有用户需要重新登录一次。

- E2B 沙箱高负载或 IDE 无响应时，打开 Solo 会话不再一直转圈：会话详情的沙箱实时探测最多等 3 秒，超时就先显示已保存的会话和历史，沙箱状态显示为「未知」；网关对已运行的沙箱查询状态时只做一次最长 2 秒的探测，不再等待 SSH、会话服务和 IDE 全部就绪（#1223）。

- 管理员通过登录页登录后，品牌设置、Token 单价等管理员设置立即可编辑，不再需要刷新页面。登录接口的响应新增 `is_admin`，与 `/api/auth/me` 一致（#1137）。

- 登录 Cookie 的有效期改为跟随 `auth.session_ttl`（`GRASP_AUTH_SESSION_TTL`），不再固定 7 天。此前配置超过 7 天时，浏览器会在第 7 天删除 Cookie 而提前登出；配置更短时 Cookie 也会随会话一起到期。已登录的浏览器在下次登录后生效（#1138）。

- 修复 Markdown 中文粗体/斜体有时不生效、原样显示 `**` 的问题：`**结论：**正文`、`**注意（重要）**这里`、`是**“关键”**步骤` 这类中文标点紧贴强调符号的写法，现在在对话回复、产物预览和节点输出里都会正常显示为粗体或斜体。只在标准 Markdown 规则因中文标点不成立时才放宽，英文、代码和本来就能正确显示的写法不受影响。

- 人工门禁只接受该门禁配置过的动作：提交未配置或空的动作会返回错误，门禁保持待审批、运行保持等待人工；此前会消费这次审批，没有匹配分支时还会把运行误标为完成（#1135）。待处理消息重排拒绝重复的消息 ID，失败时队列保持原顺序；此前重复 ID 会让另一条待处理消息丢失（#1136）。

- 从 `auth.users` 移除账号后，该账号已登录的会话随即失效，不能再访问需要登录的页面和接口；此前旧会话要到原定到期时间才失效（#1134）。

- 刷新或重连回到正在输出的对话时，已经生成的回复直接完整显示，只有之后新到的内容逐字出现；此前超长的一轮会从头逐字重放，要等很久且页面卡顿。积压过多（例如切回后台标签页）时也只逐字显示最后一小段。

- Solo 切换模型失败的提示统一措辞：保存切换状态失败且恢复原配置也失败时，提示改为「保存切换状态失败，恢复原配置也失败」；原配置已失效时，两种失败都提示「请重新选择模型重试」（此前保存失败时只说「请重试」）。

- 沙箱里的 `gh auth status` 显示 GitHub 凭据的真实账号，不再一律显示 `grasp-selected`。手动填写 github.com 的 Token 时，服务端会查询一次账号（最多 5 秒，失败照常保存），凭据列表也会显示 `@账号`；已有的手动 Token 需重新填写一次才会记录账号。GitHub Enterprise 等其他主机的 Token 不查询，仍显示 `grasp-selected`，认证不受影响。

- 平台产物 MCP 的 token 改为跟随所属对象：工作流运行处于排队、运行或等待人工时有效，结束后失效，续跑后自动恢复；Solo 会话在启动、运行和停止中有效；测试沙箱在沙箱存在且未出错时有效。回收同一运行里的任何沙箱、重试和服务重启都不再让正在执行的节点断开 MCP；服务重启或请求落到其他副本时，`node_complete` 仍要求填写交接说明。运行结束后保留调试的沙箱仍可打开终端和 IDE，但不能再调用平台 MCP（#797）。

- Cursor 模型列表与 Cursor CLI 2026.11.11 对齐：新增 Gemini 4 Carbon、Gemini 4 Hydrogen、Claude Fable 5.2（含 Fast 版）和 DeepSeek V4.1 Flash 1017 各档位；移除 CLI 已下线的 Gemini 3.6 Flash 与 Gemini 3.7 Flash。已选用这些旧模型的 Agent 仍会把原 ID 交给 CLI。

- E2B 沙箱到达最长时长后改为暂停并保留内存快照，不再被直接销毁（网关 `e2b.autoPause`，默认开启）；续期被 E2B 时长上限截断时网关记录警告。Solo 终端和 IDE 打开时会自动恢复已暂停的沙箱，后台会清理已在 E2B 侧消失的沙箱；网关状态探测失败显示为「未知」，不再当作沙箱不存在（#1217）。

- **不兼容变更**：沙箱网关配置按 Docker、Kubernetes、E2B 分离，拒绝混合后端和未知字段；Docker/K8s 的镜像、资源和 profiles 归各自后端，端口使用顶层 `ports`。E2B 使用具名 `templates` 与可选 `defaultTemplate`，显式配置 API 地址，移除 `domain` 和重复 image 映射。Grasp 的沙箱内存 `0` 跟随网关/选中模板；设置页支持清除内存覆盖。`SBGW_IMAGE` 改为 `SBGW_DOCKER_IMAGE` / `SBGW_K8S_IMAGE`，`SBGW_E2B_DOMAIN` 改为显式 `SBGW_E2B_API_URL`（可选 `SBGW_E2B_SANDBOX_URL`），旧变量即使为空也会使启动失败；`compose.e2b.yaml` 新增必填 `GRASP_CONFIG`（参照 `sandbox-gateway/deploy/e2b/grasp.example.yaml`）。请使用新的独立配置示例并同时更新 Grasp 与 gateway。

- **不兼容变更**：Git 授权改由仓库配置。「设置 → 仓库」里每个仓库可以选择一个访问凭据（GitHub / GitLab Token 或 SSH 密钥，须与仓库地址的协议和主机一致），并填写提交用户名和邮箱；工作流在设置里绑定要克隆的仓库，启动运行时可以取消部分仓库或改分支，所选仓库固定到这次运行。Agent 上的 Git 授权、默认配置里的 Git 授权和「继承 Git」开关已删除，工作流变量的 `repos` 类型和 Agent 环境变量 `GIT_REPOS: ${vars.repos}` 不再生效（Agent 环境变量也不能再设置 `GIT_REPOS`），旧数据不迁移。升级后请：在「设置 → 仓库」登记仓库并选择凭据和提交身份；在每个工作流的设置里绑定仓库；删除输入节点里的 `repos` 变量和 Agent 环境变量里的 `GIT_REPOS`。导入的工作流不带仓库绑定，需要在本工作区重新绑定。平台不再把环境变量里的 `GITHUB_TOKEN`、`GITLAB_TOKEN`、`GIT_SSH_PRIVATE_KEY` 等 Git 身份交给沙箱，没有为仓库配置凭据时只能匿名克隆；已有的共享沙箱升级后会重新准备一次。单独运行沙箱镜像时仍可用这些变量。

- Solo 支持提问和表单：Agent 授予了「提问 ask_question」或「表单收集 ask_form」时，在 Solo 里调用会在这条回复下方显示可点选的卡片，推荐项默认选中；提交后作为下一条消息发出，格式与工作流澄清一致。引导新建的 Solo Agent 默认授予提问、表单、产物预览和应用预览，`AGENTS.md` 改为使用平台的 `ask_question`。已有的 Solo Agent 不会被改写，可在 Agent 的「能力」里勾选这些工具。

- 工作流运行一律使用共享沙箱：同一次运行的节点复用沙箱工作区、已安装依赖和未提交修改。「工作流默认配置」里的「共享沙箱」开关已移除，已有工作流保存的 `defaults.sandbox.mode`（包括 `per_node`）不再生效，升级后新启动的运行和进行中运行的后续节点都使用共享沙箱。共享沙箱被其他会话占用或工作目录不兼容时，该节点仍单独使用一个沙箱。

## 3.3.0 — 2026-11-11

> 此前 GHCR 上发布过的 `3.3.0` / `3.4.0` 镜像来自已回滚的失败版本，已撤下；本版本重新使用 `3.3.0`。拉取过旧 `3.3.0` 镜像的机器请执行 `./start.sh pull` 更新本地镜像。

- 删除不再被调用的代码：工作流节点的自动推送与建 MR、GitLab 仓库判断、沙箱能力与变更探测、SSH 注入打包、旧的公开分享消息清洗、未挂载的顶栏组件，以及多个开发期预览页面和配置；功能与接口不变。
- E2B 模板准备直接校验并使用固定 digest 环境镜像中的 bootstrap 和 `IMAGE_LEVEL`，移除重复文件上传；构建文件上传接口不可用时不再因此失败，镜像内容与源码不一致仍会拒绝构建。
- Solo 会话可以「停止环境」：先把工作区打包备份（配置了 `solo_backup.s3` 时存到 S3 兼容存储，否则存在服务端本地 `data/solo-backups`），再停止沙箱，停止后不占 Solo 配额，对话保留。点「恢复」时原沙箱还在就直接启动，E2B 沙箱连进程一起恢复；原沙箱已不存在则新建沙箱并从备份还原工作区。`node_modules`、`.venv` 等依赖与缓存目录不备份，单个备份默认上限 4 GiB（`GRASP_SOLO_BACKUP_MAX_BYTES`）。
- 引导创建的 Solo Agent 自带一份 `AGENTS.md`，要求 Agent 需要用户选择时用文字列出选项并等待回复，不再调用 Solo 无法应答的 AskQuestion 工具（此前会显示为失败的工具调用）。已有的 Solo Agent 不受影响，可在 Agent 设置里自行加入同样的说明。
- Solo 沙箱名额已满的弹窗显示整个工作区已用名额，列出仍占名额的失败会话，并说明其余由其他成员占用，可直接停止或关闭自己的会话（#1201）。
- 私有网络（`sandbox.private_endpoints`）下的预览不再需要通配子域名和 `GRASP_PREVIEW_ADVERTISE`：预览统一走 `/preview/...` 路径代理，并继续校验预览端口归属当前沙箱（#1198）。
- 移除 v3.3 / v3.4 的 Solo 迁移、存储认证与外部执行控制体系，回到 v3.2 的数据格式；保留其后的通用修复（见下）。
- 修复首页 Solo「全部会话」点击后白屏：现在在首页弹窗列出全部 Solo 会话，直接访问 `/solo` 也显示会话列表（#1200）。
- 修复沙箱 Web 终端里 `agent`、`claude` 等 Agent CLI 提示 `command not found` 的问题：SSH 会话现在拿到完整 PATH（#1195）。
- 看板与状态栏把正在回复中的「等待人工」运行计入执行中（#1180）；侧栏历史保留失败的运行，不会被更新的 Solo 会话挤掉（#1181）。
- 修复回复仍在流式输出时思考尾部被收起（#1187）、手机上聊天输入框异常变高（#1178），以及 Agent 测试对话、PM 对话和评论输入框在输入法确认候选词时按回车直接发送的问题。
- 引导页的团队模型选择框不再溢出，并显示继承模型的提供方图标（#1190、#1192）；英文界面下公开分享页与审批、运行等接口报错显示英文说明（#1163）。
- Kubernetes 沙箱停止前确认进程已退出；网关清理孤儿工作负载前再次核对记录，数据库出错或请求取消时停止清理。服务启动恢复期间先接管终止信号。
- `./start.sh dev` / `sandbox` 构建时 npm 镜像站失败会回退官方源（#1158），Docker CE 在清华源 403 时依次回退其他镜像（#1188）。

- E2B 暂停期间保留原有本地端口并关闭转发连接；网关重启先预留全部持久化端口，再连接 provider，避免自身 HTTP 请求抢占端口而导致恢复偶发失败。

- Solo 首条消息等待沙箱启动时，定时恢复不再把创建或拉取镜像中的沙箱误判为恢复失败；启动或模型准备阶段的失败会保留为聊天中的可见回复，刷新后仍能查看。

- Sandbox startup reuses one authenticated SSH connection to install helper files and permissions. The optional MCP proxy releases inherited SSH pipes when daemonizing and does nothing without host mappings. Runtime startup rejects empty-password SSH probes even when an imported template enables them, avoiding PAM delays before public-key authentication while retaining password fallback.

- Kubernetes gateway connections preserve ports published after sandbox creation, so opening a preview channel no longer removes its Service port.

- Grasp can route Docker, Kubernetes and E2B sandbox connections through an authenticated gateway, keeping chat, SSH/files, terminal, IDE and browser access on the existing Grasp entry points. Named gateways retain existing sandbox bindings when the default changes; optional environment profiles resolve provider images in the gateway. Legacy direct mode remains the default.

- Solo 和工作流聊天切换工具或模型组时沿用现有沙箱，不再补克隆仓库或重写 Git/SSH 配置；仓库缺失或网络不可用不再阻断切换，失败回滚也保留工作区。

- 聊天支持拖拽添加多个附件，展示文件名称、类型和大小；图片、音频、视频使用对应类型图标并支持在线查看或播放，保留下载与失败提示。文件分段读取沿用现有登录、分享和嵌入权限校验。

- 修复 CodeBuddy 用量快照延迟造成的漏计：以原生会话累计量核对每轮消耗，扣除已入账的历史和失败轮次，并从输入总量中扣除缓存；缺少模型归属的部分明确标记为未完整核验。

- 修复 Token 计量的故障恢复：日志目录仍不可写时，也会在 SQL 恢复后将内存中的待处理用量写入账本。

- 修复 Token 计量与汇总：状态栏、工作区和统计页统一纳入 Solo / Studio；校正缓存与恢复会话的重复计数，保留重试和中断时已报告的消耗，并通过持久化重放避免数据库短暂故障造成丢失或重复。未完整上报、待入库和无法核验的历史记录会明确提示；执行中计数包含启动中与运行中的 Solo 会话。

- Solo sandboxes retain their workspace after host or Docker restarts. Startup reconciliation resumes the original stopped container, preserves data on status or recovery failures, retries recovery and queued messages, and reports genuinely missing sandboxes clearly. Existing Docker containers receive the updated bootstrap during recovery.

- Mobile workflow conversations use the existing chat interface directly, including deep links and reloads, and keep the chat mounted when resizing. The old pending-card page and return-to-list navigation are removed. Approval sharing remains available through the conversation menu and preview toolbar.

- Agents can send workspace files as versioned chat attachments, with original downloads and previews for common images, audio, video, PDF and text. Artifact bodies and message payloads now use persistent file references instead of SQL blobs/base64; existing data remains readable during a resumable, verified migration. Back up the database together with the file directory; imported files remain private to authenticated WebUI users.

- 移动端表单控件在窄屏保持至少 16px，避免 iOS Safari 聚焦输入框时触发整页自动放大；新增 Chromium/WebKit 的全路由缩放与溢出回归验证。

- **Optional E2B sandbox deployment:** a separate `compose.e2b.yaml` and native Go gateway driver connect Grasp to prepared E2B Cloud/self-hosted templates through private endpoints. Includes persistent connection recovery, lease renewal, deletion retries and isolated preview origins for root paths, WebSockets and page tools. Enable it explicitly; Docker and Kubernetes defaults are unchanged. See the E2B deployment guide for template resource constraints and pause/reinstall limitations.

- E2B preview switching republishes and probes displaced application ports before changing the shared injector, keeping earlier previews reachable. Its deadline cleanup regression test now follows the provider's actual create count and no longer depends on a fixed wall-clock stage.

- SSH commands retain stdout when an empty stderr stream closes concurrently, preventing successful sandbox scripts from occasionally returning empty results.

- Agent model settings distinguish the default model configuration from the configurations allowed for switching. "All active configurations" explicitly includes configurations across coding tools and those added later, with matching Chinese and English labels, hints, and inherited summaries.

- Run artifacts can be edited by hand while the run waits for a person with an idle session, or after it fails. Structured artifacts open in a form with a JSON view, other text artifacts in a code editor, and `page.html` can switch to a live preview. Each changed save becomes a new version under the original node. Concurrent edits are detected, and unsaved edits are guarded when switching views, leaving the page or sending a clarification message. Shared, embedded and Solo views stay read-only.

- Feedback rounds no longer show the "Agent summary" block, and confirming a dialogue no longer runs the hidden summary turn. Older rounds that carry a summary display without it.

- Codex device-code sign-in consistently reports upstream connection loss and truncated responses as retryable sign-in service errors.

- Codex ChatGPT sessions continue after platform renewal or re-login. Credential edits preserve concurrent token refreshes, and graceful shutdown waits for renewals to be saved. Device-code sign-in follows the shared UI controls and themes, fits narrow screens, and supports keyboard navigation and a direct fallback to pasting a login file.

- Grasp now renews Codex ChatGPT logins itself. Codex credentials can be added or re-logged with a ChatGPT device code, and pasted `auth.json` files must contain a `refresh_token`. Sandboxes receive a copy without the `refresh_token`, updated whenever Grasp renews; a turn rejected for its login is renewed and retried once. The credential list shows the account email, last renewal and renewal status. Configure with `codex_login.refresh_lead`, `codex_login.check_interval` and `codex_login.auth_base_url`.

- Shared main-chat Stop targets the turn the visitor saw and rejects stale requests without changing the queue. Sharing hints explain that Solo and review Stop clear everyone's queued messages, while clarification keeps them.

- Shared main-chat connections keep their retry backoff when a snapshot is immediately followed by an error, and reset it after five seconds of healthy streaming.

- Shared main and independent preview chats can stop the active reply. Interrupted replies keep their partial content, drafts survive stopping, and independent chats can continue on the same connection.

- Preview chat composers offer Pick an element in the "+" menu. Picking returns the selected element to chat, and Escape cancels while preserving the draft and attachments.

- Preview frames apply the host theme before the loading screen is painted and retain it on reload without changing the account theme preference.

- Shared main chats show the live pending-send queue and recorded reply statistics. Image previews open above the full Page Harness card, inherit the sharing language, and close with Escape or the backdrop.

- Shared previews keep the opening language within that preview instead of changing the recipient's Grasp preference. Main-chat reconnections back off and stop when the conversation is unavailable; viewers share one live snapshot and receive only changed transcript tails.

- Shared app chats stream thoughts, tool activity and replies with the regular chat timeline and elapsed time. Shared links and direct previews carry the opening language into the app toolbar and chat, including after a reload.

- Preview frames load only preview views. Preview proxies filter workspace session cookies, and workspace endpoints check the origin of cookie-authenticated requests. A request that carries two valid session cookies is signed out instead of picking one.

- Workspace pages refuse to load in an iframe. Set `GRASP_FRAME_ANCESTORS` to the origins that may embed them.

- `/preview/` pages run in a sandbox without the Grasp origin. Popups, dialogs, downloads, and cross-origin requests to the app's own paths keep working, app cookies and `Authorization` still reach the app, and Web Storage falls back to per-page memory.

- Solo chat in a new-tab app preview streams replies and updates turn status without a page reload.

- Model and provider icons follow the preview drawer's current light or dark theme. Monochrome marks stay legible and color marks retain their original colors.

- **Preview chat messages:** Direct and shared app previews open with the same floating chat. The composer shares attachment, model, and @ controls. Guests can reference public GitHub issues and pull requests. Picked elements appear as annotation chips while the Agent receives their context.

- **Preview chat:** Solo direct previews use the full Solo chat. Workflow previews and both anonymous sharing modes use the regular chat composer and model picker. Shared main chats apply model choices to the original conversation. Independent chats switch within the app sandbox's active model group. Drag the floating toolbar or move it with the arrow keys, and it keeps its position when the page reloads.

- **Sandbox preview:** The back, forward, and reload icons render in the app preview and sandbox browser toolbars, and the Vue console stops repeating missing-icon warnings.

- **App preview sharing:** Solo and workflow previews can copy a link that lets guests open the app and chat without signing in. Choose a separate guest chat or explicitly share the main conversation's text history and message queue. Solo's signed-in direct preview Chat now opens its existing conversation.

- **Direct shared previews:** Shared app links open the full app with the same floating Chat and Pick controls as a direct preview. Solo's preview can resolve chat tickets in sandboxes where artifact MCP credentials are only configured inside the Agent.

- Direct app previews can render the floating toolbar and open chat on pages with restrictive style, connection, and frame policies. App CSP protections, including sandboxing and frame-ancestor restrictions, stay in force.

- **Solo previews:** new preview-enabled Solo sandboxes can register an app on a separate port and open it from Resources. Solo artifact pins appear in the Artifacts drawer, and clicking an HTML thumbnail opens its preview. The Agent's Solo tool list hides actions that require a workflow, and failed preview registration identifies missing port mappings.

- **Live review previews:** the chat stays in sync with the selected candidate when a WebSocket update arrives ahead of the request acknowledgement.

- The chat message navigation rail has a clear gap from the transcript in narrow panels and preview drawers.

- **Chat references and links:** a sent message shows each `@` reference as a chip where it was typed instead of only above the bubble, and a message starting with `@#815` no longer turns into a large heading. Links in chat open in a new window. Links to `localhost` or `127.0.0.1` open the resources panel and load in a new tab of the sandbox browser, since those addresses only resolve inside the sandbox; without a sandbox they open in a new window.

- **Workflow clarification:** A message sent while a clarification node is opening is processed once. Resuming an interrupted visit still retries its unanswered message.

## 3.2.0 — 2026-11-02

Solo and workflow chats support `@` references to Solo sessions and GitHub issues/PRs, clarify and review chats render directly from server-side dialogue state, queued chat turns persist across server restarts, Git credentials add GitHub device-flow login and unified SSH keys, and settings and Agent Studio layouts are refreshed.

- **@ references in workflows:** the home page Workflow composer, clarification and review chats inside a run, and gate hot revisions now accept the same `@` references as Solo: your own Solo sessions, and GitHub issues and PRs from the workflow's or run's `repos` repositories. The agent of that node reads them as in Solo. A Workflow launch can carry only references, and switching workflows clears them. The reference picker and chips also look and move differently, in Solo too: the highlight and tab underline slide, rows keep their place while results refresh, icons are tinted by state, and motion is reduced when the system asks for it. Typing `@` after Chinese text or IME input also opens the picker directly. The anonymous shared approval page does not offer references.

- **Clarification and review chats follow the server:** in Inbox, run details and shared approval links, the conversation now shows exactly the state the server reports. A turn that is still running, was stopped, or is waiting in the queue is no longer shown as "no output this turn", and reconnecting or reloading no longer leaves duplicate or stuck turns. A stopped turn with no reply reads "(已中断)", and sending a new message replaces the retry button on a failed reply.

- **Sign in with GitHub for Git credentials:** when the deployment sets `GRASP_GITHUB_OAUTH_CLIENT_ID` (the Client ID of its own GitHub OAuth App with Enable Device Flow checked), adding a github.com GitHub credential offers "Sign in with GitHub". The page shows a one-time code to enter at github.com/login/device; after you authorize, the token is saved as a regular GitHub credential with scopes `repo read:org workflow`, and the row shows the GitHub account. Existing github.com GitHub credentials get "Sign in again" to replace the token without changing bindings. The credential form's Host field is now "Site", shows the scheme, strips a pasted `https://` and marks official, self-hosted or invalid values. Self-hosted GitHub Enterprise and deployments without the client ID keep pasting tokens.

- **SSH key credential (incompatible change):** the separate "SSH private key" and "SSH known hosts" credentials are merged into one "SSH key" credential with a required private key and optional known hosts, editable later on their own. An Agent can bind several SSH keys, and each key brings its own known hosts into the sandbox; a key without known hosts accepts new host keys on first connect as before. Existing standalone known-hosts credentials and the hosts choice on Agent Git bindings are removed on upgrade, so re-enter your known hosts on the matching SSH key.

- **Settings pages redesign:** settings, credentials, model groups, external MCP, notifications, projects, variables, schedules and audit pages share a new header and card layout, and most show a summary strip (for example configured credentials, enabled model groups, running runs or sandbox usage) built from data the page already loads. Model group rows show their coding tool and whether they are available, disabled or need attention, and the credentials tabs show counts. When the workspace assistant is not set up, it now shows a short setup guide with the steps and what the assistant can do.

- **Built-in agents run straight through:** newly created Implement and Test & review agents (from onboarding, the PM or Agent studio templates) now have human review off, so after you confirm the clarified requirement the default workflow runs implementation, test & review and delivery without stopping. Turn review on in an agent's capabilities page if you want it to wait for you. Existing agents keep their current setting.

- **Shared sandbox on for new workflows:** workflows created in the editor, by onboarding, or with "Create from default baseline" now start with Shared sandbox turned on, so nodes in the same run share one sandbox and workspace without changing Workflow defaults first. You can still turn it off there. Existing workflows keep their current setting, and imported or copied workflows keep the defaults they came with.

- **Model groups in Agent settings:** the option that includes every active model group is now called "Use all model groups" (「使用全部模型组」) instead of an "inherit" label, so it is no longer confused with "Inherit defaults". The model section now asks for the default startup model group first, then lets you choose between all model groups and selected groups with a segmented control. Switching only changes the panel below it. In selected mode, the default group appears as a fixed row. Reset now sits next to the section title. Saved settings are unchanged.

- **@ references in Solo:** type `@` in a Solo message, including the home page composer when starting a new Solo session (or use the "+" menu), to reference another of your Solo sessions or a GitHub issue or pull request from the session's repositories. Typing `#number` or pasting an issue or PR link works too. The agent gets a summary of a referenced session and can read its full conversation as it was when the turn began. GitHub items are checked with the sandbox's Git credential and read by the agent with `gh`. A message can carry up to 5 references, shown as chips in the message and the queue.

- **Solo sandbox limit and running order:** admins can change how many Solo sandboxes run at once under Settings → Capacity, applied immediately and kept across restarts. Solo sessions in the running list now stay in start order, newest first, instead of jumping to the top on every reply.

- **Sidebar queued group:** queued runs now sit in their own collapsible 排队中 / Queued group below 自动过程 instead of crowding the top of 正在执行; 正在执行 no longer counts them.

- **Queued messages survive a server restart:** messages waiting behind a running reply in Solo, clarification, review and gate revisions are stored, and after a restart they run in their original order instead of being lost. A reply the restart cut off is marked as interrupted, and workflow conversations offer a retry. Queued Live requests are marked failed so their card offers a retry; share-link visitor conversations are not covered yet.

- **Long agent turns:** a turn is no longer stopped while the agent is still working. Solo turns were cut off at 60 minutes, PM, channel and scheduled-task turns at about 10 minutes (scheduled tasks gave up waiting at 30 minutes), and Agent test chats at 10 minutes; none of them has a default total time limit now. A turn that goes silent is still stopped by the no-activity limit. Limits you set yourself still apply: the workflow node time limit, a channel's turn timeout and `SANDBOX_TURN_MAX_DURATION`.

- **Agent studio layout:** the agent list no longer takes a column of its own. Click the agent name in the top bar to search, switch agents, open Agent defaults, create, import, export, rename or delete, which leaves more room for the file tree and editor. Switching agents keeps the current tab instead of jumping back to the workspace directory. Agent and Agent defaults tabs are larger, show counts as small badges instead of "(n)", and use a sliding underline.

- **Workflow and approval queued messages:** in clarification, run details, review gates and shared approval links, a message sent while a reply is still running now appears only in the queue panel and enters the conversation when its own reply starts, matching Solo and the page after a reload.

- **Conversation side panel memory:** each chat, including Solo conversations, remembers whether its right-hand panel was open and whether it showed Resources or Artifacts, and restores that when you return, also after a page reload. A chat you have not opened before follows the last state you used.

- **Solo queued messages:** a message sent while a reply is still running now waits only in the queue and enters the conversation when its turn begins, instead of also showing an early bubble with an empty reply that disappeared on reload. Solo also shares the workflow pending queue panel, supporting drag reorder, withdraw-to-edit (preserving text, images and `@` references) and removal.

- **Onboarding and credential management:** closing the first-run wizard remembers dismissal so it no longer reopens on every login, and splits Git credentials into a dedicated step before repository setup. Every workspace credential can now be deleted directly from its row.

- **Token analytics cache hit rate:** the KPI cache hit rate now includes cache writes in its denominator (matching the trend chart) and caps ratios below 100% at `99.9%` so partial misses never display as a false `100.0%`.

- **Light theme, sidebar and mascot polish:** light-theme secondary text, placeholders, borders, sidebar rows and modal hover labels have stronger contrast on white surfaces; sidebar status metrics are labeled; and the home mascot and brand mark add idle, tap-combo and composer-reactive animations (respecting `prefers-reduced-motion`).

- **Chat turn safety:** an unexpected failure inside one chat turn now ends that turn with an error and lets queued messages continue, instead of stopping the server. A Solo conversation that stays busy without updates checks the session and recovers a missed completion without a page reload; long silent tool calls keep their connection.
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  images to `*:3.2.0`.

## 3.1.0 — 2026-10-30

Agents can run Kimi Code, keep several model groups, and execute in a worktree image. Conversations stay on the same visit through reconnects, queues and workflow switches.

- **Run list spacing:** restore horizontal padding inside desktop rows so titles and actions have room within the hover highlight.

- **Workflow chat synchronization:** clarification, run details and live conversations share one message processing loop for queue state and recovery. Missed startup, output and completion updates recover without a page reload, while newer replies, queued messages and drafts stay intact. Tool-first replies and growing tool details remain visible across watchdog updates and healthy automatic observations. ACP bursts preserve their output, errors and completion notifications. Saved tool summaries count only their own reply; empty replies no longer reuse earlier timeline steps. Late send, confirmation and artifact responses stay with their originating visit when switching workflows.

- **Page Harness icon:** CoCo now uses the Grasp character with gentle sway, breathing, blinking and hover feedback, respecting reduced-motion preferences.

- **All configured model groups:** Agent defaults and individual Agents have a switch to inherit every active model group, including groups added later. This mode uses a generic group icon and a short explanation; the default startup group is selected separately. Inheriting Agents follow this setting, including workflow launch validation, and unavailable groups still require valid authorization before use.

- **Translation dependency security:** upgrade Vue I18n to a supported release with fixes for translation HTML and parameter escaping.

- **Workflow confirmation:** the current node stays visible while a clarification or review is being confirmed and its successor is still undecided, including when confirmation arrives before the run finishes entering its waiting state.

- **Kimi Code subscription and reasoning:** Kimi Code now uses the official Coding Plan endpoints and model IDs with subscription-console API keys. Supported models offer `low`, `high` and `max` thinking strengths, confirmed by the native CLI before the next turn. Parallel chats keep separate model and thinking settings, and previously saved K3 model IDs map to their subscription equivalents.

- **OpenCode model availability:** official backends synchronize the native model catalog at startup in sandboxes and worktrees, so manual refresh commands are no longer needed. Ordinary chat messages do not trigger catalog checks or refreshes. Missing or retired selections fail with a clear startup error, and deprecated entries are excluded from the provider's model catalog.

- **Switching workflow conversations:** selecting another running workflow clears the previous reply while the selected conversation loads. Delayed snapshots and old connection events cannot restore another conversation's thought, tools or task, including when both runs use the same node name or the user switches back quickly.

- **Concurrent workflow chat:** delayed queue frames cannot restore completed messages or stop a newer reply. Reconnecting windows receive their own session snapshot; message identities remain attached through queues, streamed replies and saved history, including repeated text. Concurrent session cleanup and sends share one processing queue, and stopping a reply cannot cancel the next reply. A rejected WebSocket request reports an error only to its sender without ending another window's active reply.

- **Workflow chat recovery:** stalled connections reconnect automatically and restore the active reply, queue and completed token usage. Failed handshakes keep retrying; recovery preserves subsequent replies and their streamed segments. Saving an intermediate reply segment no longer hides its still-running thought or reply when another message is queued. Starting an annotated message removes its own pending row, including when the host adds a preview selection or the opening frame is replayed. Waiting for the next node to start no longer ends the live conversation.

- **Chat process folding:** opening a finished reply's elapsed-time row now keeps each thought in its own collapsed “思考过程” row alongside tool groups. Thoughts expand independently, and “expand all” still opens them together.

- **Solo chat display:** an empty running chat opens directly to the composer. Model and reasoning changes apply from the next message without an informational banner. Completed thought/tool details collapse at the end of a turn and can be opened again, while the final reply remains visible.

- **Shared chat details and theme-aware logos:** Solo, workflow, Agent test and PM replies use the same timeline, time hint and information popup. Each new reply keeps its actual Agent, coding tool, model, reasoning and per-turn token/duration snapshot; later selections do not relabel old replies. Missing historical fields remain unavailable. Colored model logos no longer receive a forced white background in dark mode.

- **Native CLI reasoning and history:** OpenCode variants now reach the model API with the requested reasoning strength, declared reasoning capabilities are preserved, and thoughts returned by the model appear in chat. Cross-group DSH settings use the target group's choices. Codex loads native MCP configuration and recognizes read-only history access; recoverable model-metadata notices no longer fail successful replies. Result-only stream-json replies retain their final text, and terminal usage totals replace incremental samples to avoid counting tokens twice.

- **Worktree conversation switching:** changing coding tools keeps the local worktree and its files, replaces the backend process and updates its connection port. OpenCode and CodeBuddy load artifact-store MCP from the selected configuration directory. Saved Solo model choices also update other open views immediately.

- **Multiple model groups per Agent:** bind groups across coding tools and select an explicit default. Solo selectors include models from every bound group and keep identical model IDs from different accounts distinct. Model and tool changes apply at the next turn, preserving the workspace and handing prior conversation to the new tool. Unavailable selections require an explicit replacement. Successful configuration changes refresh open selectors in the same browser, including other tabs. The artifact-store `get_history` tool provides current-session history with scoped, snapshot-based pagination.

- **Accepted chat messages:** Workflow, Solo and gate chats show each accepted send once while waiting for live frames and saved history. Repeated text and image-only sends retain separate turns and queue order; rejected, edited or cancelled pending messages are removed correctly. Queuing another message preserves the current answer's streamed segments. Gate replies stay attached to their own request without duplicating saved preview feedback, and the LLM transcript receives live frames and reconnect recovery.

- **Worktree Git authentication:** Agents now receive their selected Git credentials for commands after checkout, including `git push` and GitHub/GitLab CLI operations. Each backend uses private credential files and Git configuration, so concurrent nodes keep their own authorization and an empty selection cannot inherit the server's credentials.

- **Reliable live message delivery:** repeated identical clarify replies stay in separate turns, including when the new reply text matches the previous one and the saved snapshot has not arrived yet. Completion refreshes are no longer lost, and stale detail or preview-feedback responses cannot overwrite newer context. PM retries a failed cold-start history read on the next idle frame of the same connection and still isolates back-to-back turns. Agent Studio reconnects without deleting an older same-text turn or duplicating the turn that started while the socket was down. When a reconnect flush delivers new output before `turn_begin`, the restored open reply keeps both the event-log prefix and that output. Slow chat subscribers close the WebSocket even when a data write is blocked, so Solo, PM, and Agent Studio can reconnect. A Solo reconnect snapshot restores session status and model state that is not kept in the replay buffer, and a slower session read started before that snapshot cannot overwrite it.

- **Repository settings:** a repository now stores only its name, description, URL, default branch and directory. Access methods, credential bindings and environment variables are removed from the repository form, API and Solo snapshots. New sessions and restarts use the current Agent's environment, credential bindings and Git authorization, including its existing default inheritance. Upgrade deletes those historical fields and does not copy them onto any Agent; a private repository that relied on them needs the Agent configured again. Public anonymous clones, repository selection, branch and directory checks, and platform or system variables stay as they are. Running sandboxes are not interrupted; the next restart follows the new rules.

- **DeepSeek Harness token usage:** workflow, React and Solo turns now record per-turn input, output and cache tokens from DSH's session projection, so usage analytics, cost estimates and the token ledger include DeepSeek Harness. Cached input is counted once in its own bucket; turns without a model call, unavailable caches and subagent sessions keep the previous omission behavior.

- **Clarify timeline alignment:** the in-progress 「思考中…」 indicator and label now line up with thought and tool summaries in current turns, follow-up nodes and run history. First-token placeholders, 「输出中」, other busy indicators and reduced-motion behavior are unchanged.

- **Agent chat failures:** OpenCode passes reasoning variants separately from model IDs. Gemini chats now display native streamed text, tools and failure details, with cached input counted once. Solo and Agent test chats show provider failures and refusals, including errors recovered from older empty replies, while retaining partial output and usage.

- **API model image input:** OpenCode, CodeBuddy and DeepSeek Harness model groups can declare text-only or text-and-image input for primary and auxiliary models. Saving fills missing model-directory metadata without overwriting explicit choices. Native adapters consistently honor those declarations, preventing image-capable custom models from being treated as text-only when their API directory omits capabilities. Claude Code and Codex retain their native image handling; platform-authorized tools retain their own model catalogs.

- **CLI chat activity:** Solo and Agent test chats keep an animated processing indicator visible between tool calls and reply text until the turn ends, including OpenCode, Claude Code and DeepSeek Harness. Completed tools retain their completed status, and stopped or failed replies clear the activity indicator.

- **Home scrolling:** hide the scrollbar beside the home composer while keeping overflow content accessible by mouse wheel and touch in Workflow and Solo modes.

- **Sandbox Agent recovery:** a broken ACP output stream now closes the failed connection, releases pending calls and marks the Agent disconnected. Reconnecting creates a usable session instead of leaving later messages busy forever; delayed exit handling cannot disconnect a replacement session.

- **Solo app previews:** preview registration now resolves the current Solo sandbox and its Agent's preview permissions. Existing Solo sessions also recover their MCP authorization after a server restart, while closed sessions and replaced sandbox generations remain rejected.

- **Solo message delivery:** fixed subscription races that could discard a sent message's opening frame when the queue snapshot shared its sequence number. Reconnects now resume after the last processed real frame rather than the latest snapshot, without mistaking legal replay gaps for lost frames; identical replays remain deduplicated, and the live transcript no longer requires a refresh.

- **Coding-tool credentials:** OpenCode CLI and DeepSeek Harness now save their own vendor keys as coding-tool authorizations, alongside Cursor and CodeBuddy. General model service keys remain in API accounts. Both tools can use their vendor authorization or an explicitly selected API account when configuring a model.

- **API account model selection:** model configuration reads the selected API account's model directory for searchable primary and auxiliary choices. Saved models stay available, failed reads can be retried, and original model IDs can still be entered manually. Only selected models are added to the account when saving.

- **Model brand icons:** API model options and Solo selectors show their own brand marks, including GPT, Kimi, GLM and Hunyuan, even when accessed through one shared API account. Unknown models retain the account provider mark, and color logos remain readable in dark mode.

- **Default Solo Agent:** first-time setup also creates an empty `Solo` Agent using the selected model and Git settings. Solo conversations select it by default when no valid saved choice exists; existing choices and an already customized Solo Agent are preserved.

- **First-time setup:** the existing setup window guides users through credentials, coding-tool configuration and Git. Empty steps open their setup forms directly; saving credentials or a model advances to the next step without a completed-items list. Forms stay inside the current window, and API address settings use the shared switch component. Existing credentials and models can be reused, and edits stay protected while saving.

- **Solo model controls:** startup selectors have a border, while active conversations use a borderless model control. Both show the actual model name and open a compact name-only model list with lighter shadows, small brand marks and a clear selected check. Light mode uses a white panel. Supported models offer their available reasoning levels in a small slider panel; a single-model configuration opens that panel directly. Session changes apply to the next turn, with rollback if the coding tool rejects the change.

- **Model groups and model names:** workspace model management now uses “Model groups” and “New model group” (「模型组」/「新建模型组」), including the edit dialog and group-name field. Solo selectors show each concrete model's catalog name or upstream ID instead of a configuration or API service name such as TokenHub; automatic tool selection keeps its existing label.
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  images to `*:3.1.0`. First publish of `ghcr.io/cocofhu/grasp-worktree`.

## 3.0.0 — 2026-10-26

- **Clarify conversation recovery:** delayed queue snapshots and old temporary replies no longer leave later questions read-only after submitting choices. Reconnecting after a completed turn restores the saved questions and releases the stale busy state without reloading the page.

- **Clearer token analytics:** usage structure now uses readable ranked rows with drill-down details. Model and workflow breakdowns share a full-width tabbed table with usage bars, and the busiest runs show eight rows by default with an option to expand; CSV exports still include the complete list.

- **Home default subtitle:** when the home subtitle is left blank, the line under the mascot and the settings placeholder now read 「我们应该做些什么？」 in Chinese and “What should we do?” in English. Saved subtitles stay as written.

- **Workflow shared sandbox switch:** enable Shared sandbox in the workflow editor’s default settings and save. New runs use that selection directly; the separate platform-wide enable flag has been removed. Workflow settings now use consistent groups and switches, with searchable variable-type and Agent selectors.

- **Simpler account and inheritance settings:** Credentials separates coding-tool authorizations under Agent CLI from model service API accounts, both with provider logos. Removed the separate connections list, add-connection entry and model catalog. New Agents inherit by default; Agent metadata collapses inherited settings into one card; switching inheritance off restores local choices. The card keeps its size, and save feedback transitions smoothly. Removed automatic credential slots and old-format inference; only explicitly created current credentials are listed and used.

- **Credential hosts and Agent defaults:** GitHub and GitLab credentials now store their own Host, defaulting to the official service, instead of a separate GitLab URL credential. Coding-tool and Git credentials appear in their own sections. Agent defaults can select a named model and several Git authorizations; each Agent can independently inherit either selection. Selecting a model determines the coding CLI without a duplicate tool picker.

- **Unified model bindings (breaking configuration change):** Agent creation, editing, onboarding, team creation and execution now use only a saved model configuration: coding tool + credential + upstream model. Removed legacy Agent credential slots, direct bindings and automatic migrations. Existing Agents must select a model configuration or explicitly inherit the configured default before execution. Missing or inactive references fail explicitly; changing a shared model configuration affects all referencing Agents.

- **Sandbox binding validation:** long-lived sandboxes validate applied model and Git bindings before reuse or another chat turn; changed authorization requires reopening. Messages adapters preserve gateway prefixes and avoid duplicate API-version paths. CodeBuddy model connections support Chat Completions only.

- **Conversation header alignment:** Solo sessions now use the same workspace frame as workflow conversations, aligning header spacing and resource/artifact controls. Mobile approval chats place their back and share buttons in the shared header, removing the repeated title and separate share row.

- **Multiple Git credentials per Agent:** Agents can select several saved GitHub, GitLab and SSH credentials, mark a preferred identity and optionally scope accounts to a site or repository. Selected credentials are staged in the sandbox; workflow nodes apply their Agent's bindings and shared sandboxes replace credentials when nodes change. Missing or revoked selections stop execution without trying another account. Empty custom bindings grant no Git access when inheritance is disabled; inherited Agents use the selected default authorizations. Old single-slot bindings are removed.

- **Explicit Agent model selection:** creating an Agent requires a valid selected or inherited model configuration. Turn inheritance off to choose a custom configuration; missing or unavailable configurations block progression and creation. Both Credentials and Models tabs now share one add menu for credentials and models.

- **Agent configuration controls:** the create wizard combines coding tools and models on one page, followed by Git and review. Coding tools use a compact logo list with an integrated service-region selector across create and edit. Model, credential, connection, auxiliary-model and MCP dropdowns use the shared searchable picker, with explicit unavailable-reference states and keyboard navigation.

- **Model setup wizard:** coding tools use logo cards, and one searchable credential picker automatically selects the matching authorization or service. OpenCode CLI and DeepSeek Harness shortcuts create reusable model API credentials. Creating a missing credential returns to the current model draft; back navigation preserves selections. Advanced API settings are collapsed, and dialogs support keyboard focus and narrow screens.

- **Credentials and models UI:** simplified rows show a logo, name and short subtitle, with icon actions and model enable switches. Service details stay in the editor. Provider selection now supports search, logos and 15 presets, alongside custom services.

- **Reusable model configurations:** create credentials first, then save a named combination of coding tool, credential and selected model in the Models tab. Agents bind these configurations by reference. API accounts store service addresses and keys; Added protocol adapters for Claude Code, CodeBuddy Chat Completions, OpenCode, Codex Responses and DeepSeek Harness; Cursor and Trae retain platform authorization. Missing or revoked references fail explicitly without falling back to another key.

- **Workspace credentials:** credentials now appear in compact lists grouped by coding tools, model API keys, repositories and SSH. Status, masked values and actions stay together; adding a credential uses a three-step wizard with a visible step indicator. Configure provider presets or custom API bases and keys here, then combine a coding tool, credential and model in the separate Models tab.

- **Icon motion and shapes:** functional icons across the app, sandbox chat and preview tools now share single-play hover and keyboard feedback, with reduced-motion support. Labels, logout, workflow, copy, delete and terminal glyphs are corrected; completed checks draw left to right without a dot. Only active loading states keep moving.

- **Coding tool picker:** product icons now appear before tool names in Agent, team and first-time setup. The picker hides internal configuration paths.

- **DeepSeek Harness backend:** choose DeepSeek Harness alongside the other coding tools, select Flash or Pro, and run agents with their instructions, skills and MCP tools through native dsh ACP. Authenticate with a dedicated DeepSeek API key. Requires the updated sandbox image with dsh installed.

- **Settings navigation:** clicking the selected settings icon again returns to the previous workspace page, preserving its filters and URL fragment; a direct settings visit returns to Home.

- **Sidebar consistency:** settings and workspace pages now use the same inset, rounded sidebar frame, keeping the left navigation icons and account avatar in the same positions when switching pages.

- **Segmented tabs:** run status, usage filters, editor modes and other segmented controls now share the Home switch's smooth moving highlight. Run counts travel with the highlight and reuse the matching filter's count instead of briefly showing the previous tab's number.

- **Home empty state:** removed the explanatory paragraph and view-all shortcut when no workflows are available on Home, keeping the create-workflow card without an empty spacer row.

- **Home mode highlight:** Workflow and Solo now share one background highlight that slides and resizes with a soft spring easing. The previous option stays transparent, including during rapid switching; reduced-motion preferences are respected.

- **Home mode switching:** switching between Workflow and Solo keeps the hero and mode switch anchored, and fades and slides the mode-specific controls and panels into place instead of shifting abruptly.

- **Home workflow selector:** the inline workflow picker now uses the same flat, transparent treatment as the Solo selectors instead of appearing as a raised card.

- **Workflow and Solo conversation headers:** Solo sessions now use the shared workflow conversation header sizing and compact drawer controls so both startup views have the same top bar.

- **Solo home selectors:** the Agent and repository selectors now use a flat transparent treatment in the composer toolbar, with a subtle hover/open tint instead of a raised gradient and glow.

- **Agent files editor:** fewer columns. Markdown files open in a single editor with an Edit / Split / Preview switch in the toolbar (no minimap), and version history opens from a toolbar button instead of taking a column on the right.

- **Shared run sandbox (opt-in, off by default):** a workflow can run every node of a run in one sandbox, so the workspace, installed dependencies and uncommitted work carry over between nodes. Enable Shared sandbox in the workflow editor’s default settings (`defaults.sandbox.mode = shared`). When the next node uses a different agent or different credentials, the sandbox's env and credentials are re-initialized before that node starts.

- **Loading skeletons:** the shimmer is now a soft neutral sheen with a pause between sweeps instead of a fast purple wave, blocks have rounded corners, and the skeleton fades in after a short delay so quick loads no longer flash it.

- **Conversation navigation:** hovering the message rail now opens a compact outline of every question, highlights the current one, previews the hovered reply and can load earlier messages; touch screens jump straight from the marks.

- **Artifact drawer preview:** artifacts opened in the drawer no longer repeat the name and file-name row above the content; the tab already names them.

- **Artifact preview:** the file header no longer repeats the type (e.g. “JSON”) next to a filename that already shows its extension.

- **Artifact drawer workflow:** the workflow list now matches the resource and artifact cards — node icons form the timeline, the duplicate status dots are gone, and the current step is a soft highlight with the same badge style.

- **Sidebar history:** “历史执行” rows drop the repeated clock icon and use the same text-only rhythm as “正在执行”: titles align with the section heading, a failed run shows a small red ⓘ-style mark at the row end and a cancelled run a grey dot. The “正在执行” and “历史执行” headings now carry a small run / history icon that wakes up on hover, and their rows hang off the heading with a thin tree rail to show the hierarchy.

- **Resource/artifact drawer:** the `+` button now opens a closable “New tab” next to the existing tabs instead of hiding the tab strip, and open tabs stay side by side; the redundant “Resources / Artifacts ×” heading row is gone on desktop (the toolbar toggles open and close the drawer).

- **Solo resources:** Solo now uses the same conversation shell and artifact stage as workflow runs, including shared drawer state, card sizing, previews and a new-tab action; resources include IDE, Terminal, browser and log cards.

- **Execution navigation:** active Solo sandboxes now appear with workflow runs in the shared “正在执行” sidebar, including shared row context actions. Solo conversations use the workflow conversation shell, toolbar, resource/artifact switcher and full-screen layout instead of a separate session list; their sandbox MCP now exposes the selected Agent’s artifact read/write capabilities.

- **Clarify chat:** parent classes, styles, accessibility attributes and native
  events now reach the chat column, resolving the Vue attribute warning in the
  review composer.

- **Conversation actions:** uses one readable purple for submissions and flow
  confirmation, neutral secondary/disabled buttons and quieter recommendation
  labels, including compact approval layouts.

- **Home background:** removes the separate gray-purple backdrop and aligns
  the home page, workflow edge fades and controls with the app theme.

- **Chat design:** unifies readable message typography, neutral user messages,
  composer actions, line icons, tool/thought states and artifact controls across
  chats. Motion is restrained and honors reduced-motion preferences; icon
  changes now update their shapes and sizes correctly during live replies.

- **Inbox conversation:** removes the redundant run/node heading and run-detail
  shortcut above the chat, including the desktop loading heading.

- **Conversation navigation:** previews only the last nonempty assistant reply
  for each question, preserving its paragraphs and Markdown text while leaving
  earlier progress messages out of the summary.

- **Notifications:** uses a clean inbox with small unread indicators, quiet
  status labels and a separate filter/action toolbar. Mobile rows show time and
  their destination, while long titles and run identifiers stay within the list.

- **Audit workspace:** separates view controls from filters, uses quiet inline
  counts and compact groups on the page surface, and removes repeated visible
  table headings. Event details and filter menus support keyboard navigation,
  with theme-aware mobile records and bounded dropdown positioning.

- **Usage statistics:** detail tables expand with their rows, leaving one main
  vertical scroll area. Wide tables scroll horizontally within their own bounds
  on narrow screens without stretching the page. Long model names retain a
  readable prefix and show their full name on hover.

- **Workflow notification selector:** replaces the native dropdown with a
  compact themed menu, a checkmark and soft accent selection. Keyboard focus,
  dismissal and viewport placement work across desktop and mobile layouts.

- **Run board:** status columns have subtle outlines and tinted headings, with
  inset task content and fine row dividers for clearer grouping in both themes.
  Long unbroken titles wrap without overlapping status or priority badges.

- **Inbox conversation:** detail views use a flat surface without an outer
  rounded border or card shadow on desktop and mobile, including initial loading.

- **Conversation navigation:** hover summaries display readable Markdown text
  across chats, preserving filenames and code symbols while removing formatting
  markers. Summaries are shortened after parsing; full replies keep their layout.

- **Chat theme:** conversations share the app's light and dark palette, with
  lavender user messages, clearer prose and compact metadata. Composer focus,
  artifact references and message navigation use the existing brand accent.
  Code blocks and wide tables scroll within their messages on narrow screens.

- **Conversation workspace:** chats use a shared reading column with question
  navigation, hover previews and stable jumps through loaded history. Artifact
  references open in a resizable right pane; narrow canvases use a returnable
  preview while preserving drafts and reading position. Version menus dismiss
  with their pane, filenames retain explicit run provenance, and public approval
  links keep their scoped APIs and reset on credential changes.

- **Application background:** all app routes use a clean, solid canvas in light
  and dark themes, including trailing-slash and case-insensitive workflow links.
  Removes the route-specific background whitelist and decorative shell dot grid.

- **Artifact library and settings tools:** artifacts use a compact file directory
  and wide preview, with searchable source filtering on demand and a list/preview
  switch on smaller canvases. Structured reports use document sections. Settings
  lists and Agent editors remove repeated card frames; narrow Agent layouts retain
  their configuration tabs and file history. Failed source changes never display
  another source's cached files, and deleting a final paged file returns to the list.

- **Browser icon:** uses the Grasp character in a transparent multi-resolution
  favicon, served through the existing ICO endpoint with an updated cache key.

- **Workflow, drafts and assistant layout:** workflows use a flat directory with
  compact notification controls and responsive rows. Requirement drafts use a
  document workspace with an on-demand planning inspector and distinct empty,
  filtered and error states. Assistant setup and conversations use an open canvas
  with a single composer and lightweight suggestions instead of large panels.
  Sidebar directories now use neutral surfaces, and narrower editors adapt to
  their actual available width; mobile chat controls stay clear of floating navigation.
  Failed history loading keeps its retry state until a deliberate retry.

- **Settings layout:** the narrow navigation rail stays beside a 248px category
  directory, with workspace tools first, then execution and platform settings.
  Centered forms use flat groups and fine separators, aligned labels and controls,
  and natural page scrolling. General settings scroll correctly; assistant,
  notification and external MCP forms share the layout without sidebar search.

- **Workspace tools:** board focuses on current runs and human attention;
  Token, model and cost analysis lives in Usage, with clearer filters and
  chart sections. Assistant setup and first-chat screens replace the empty
  split view and repeated settings buttons; paused conversations remain
  readable. Agent lists show full titles and group secondary actions under More.
  The duplicate board usage endpoint and unused charts are removed.

- **Settings navigation:** switching to board, workflows, drafts, or assistant
  keeps the settings directory open. The navigation rail and mobile drawer
  share this context; returning home or selecting a main section exits it.

- **Single workspace:** removes project selection and project management. The
  compact sidebar lists every workflow without search; workflow search stays on
  the management page. Board, drafts, assistant, and shared configuration have
  dedicated pages and Settings entries. Project APIs, `projectId` parameters
  and project MCP addresses are removed in favour of workspace endpoints
  (`/api/workspace`, `/mcp/workspace`); the PM tool is now
  `pm_list_workspace_agents` and Agent bundles use `workspace.json`.
  Requires a fresh install with an empty database and an empty data directory.

- **HTML preview toolbar:** removes the repeated file-information row and puts
  copy and download immediately before the enlarge control. Version selection
  and historical read-only controls remain available, including on narrow panels.
- **Unified chat actions:** Confirm & continue now sits inside the input panel
  alongside send and attachments, with wrapping for narrow panels. Draft text,
  attachments, annotations and pending sends hide confirmation with a smooth
  collapse and reveal. Sending shows progress inside its button, and reduced
  motion switches immediately. Unsent content remains protected from confirmation.
- **Yume motion:** the home mascot's tail stays attached throughout its wag,
  press and jump. Home and sidebar characters gain gentle breathing, double
  blinks and hover greetings; reduced-motion mode keeps both still.
- **Two-level navigation:** a compact desktop icon rail sits beside the
  workflow directory and recent runs. New request, pinning, contextual actions,
  account controls, and a single-column mobile drawer remain available.
- **Priority and chat controls:** the home priority chooser gains a compact
  lightning icon and a layered three-level panel; keyboard opening and short
  windows scroll the active option into view. Chat avatars, bubbles, input and actions
  share a softer purple palette with a thinner pane separator.
- **Resource card icons:** IDE, terminal, browser and logs share upright SVG
  windows with consistent size, strokes and neutral surfaces, replacing the
  mixed paper, dark terminal and planet illustrations.
- **Home and artifact visuals:** the home page uses a quieter deep-purple
  palette, layered workflow illustrations and subtle hover feedback while
  keeping its mascot, layout and controls. Resource and artifact cards gain
  softer surfaces and animated illustrations, with static reduced-motion states.
- **Agent wizard service address:** the OpenCode API Key step now hints the
  picked vendor's real default base URL (from the model catalog) as the service
  address placeholder, instead of a fixed `https://api.example.com/v1`. A vendor
  with no published address, or a self-hosted gateway, falls back to neutral
  copy. The field stays optional and blank by default.
- **Control-plane restarts no longer wait for agents:** on SIGTERM Grasp now
  stops scheduling, finishes in-flight HTTP requests (at most 10s) and exits,
  instead of draining agent runs for up to 10 minutes (which outlasted
  `kubectl rollout status` timeouts). Sandboxes keep running. On startup, an
  autonomous agent node whose sandbox is still alive is reattached and its
  current visit continues: a turn still running is awaited, a finished one is
  read back from the sandbox event log, and the main prompt is not resent.
  Queued runs stay queued. Other in-flight nodes (clarify, human-facing,
  non-agent) re-enter at the same node. If reattach fails, the node retries in
  a fresh sandbox as before.
- **Live request card while generating:** in the preview chat drawer, a Live
  request (for example「趣味细节」from the element card) now shows its card
  right away with a loading animation (skeleton rows and a sweep; static
  under reduced motion) instead of an empty「我」bubble. The full card with
  switch / adopt controls still appears under the agent reply once the
  candidates are ready (#813).
- **Candidate switcher clicks:** the in-page switcher no longer rebuilds its
  buttons when nothing changed, so ‹ / › and「原版」clicks are no longer lost
  on pages that keep changing (animated candidates, HMR), and switching no
  longer cuts off the candidate fade (#813).
- **Preview pick on any port:** with IP-direct preview, `set_preview(port=X)`
  now gives the reviewer's new-tab link (`IP:$PREVIEW_PORT`) the page on port X
  with pick injected, even when the app does not listen on `$PREVIEW_PORT`
  (e.g. Vite on 5173). Only the last registered port per sandbox has pick;
  if `$PREVIEW_PORT` already serves another app it keeps the entry. Sandbox
  service ports (SSH, VNC, IDE, CDP, sandbox backend) are rejected. Agent
  prompts now say not to register backends and to self-test on
  `127.0.0.1:<app port>`. Sandboxes on an older runtime bundle keep the old
  behavior until the bundle updates.
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  images to `*:3.0.0`.

## 2.2.0 — 2026-10-15

<img src="media/yume-mark.png" alt="Black-and-white ghost cat, the Grasp mascot" width="120" />

- **Home mascot:** the home page, the desktop sidebar, and the login page now
  use this black-and-white ghost cat (yume). White body, ink outline, grey
  cheeks, a small tail. The home hero is the cropped cat (240×200) with no
  wordmark and no logo-mark. It floats, blinks, and wags its tail; hovering
  makes the eyes follow the pointer; pressing squishes it and it springs
  back. Reduced motion keeps a still cat. Light theme drops the sparkles and
  uses a light shadow. The sidebar shows it at 28px and the login page at
  48px (#794, #798).
- **Home subtitle:** the sentence under the home mascot now shows the brand
  setting「首页副标题」(`home_subtitle`) and falls back to the locale default
  (zh「先说清，再动手」/ en「Clarify first, then act」) when it is blank. The copy
  is one uniform color and no longer highlights only its first half.
- **Run canvas handoff:** a node with post-run review (e.g. the 实现 node) no
  longer loses its handoff when the reviewer clicks「确认并流转」. The handoff
  and its source are preserved through review confirm, revise refresh, and
  clarify/react resume, and the platform fallback still writes one when a node
  with a downstream left none. The「实现 → 测试评审」edge shows the handoff chip
  again and the downstream prompt gets the upstream handoff, including after a
  test-fail loop-back (#796 follow-up).
- **App preview:** the "may be stuck" warning now appears after 60 seconds of
  connecting instead of 20, matching the advertised 30–60 second first launch.
  The "please wait" hint is hidden once the warning shows (#802).
- **Run canvas handoff:** traversed-edge handoffs are now a compact "⇄ 交接"
  icon chip instead of a truncated slice of the text. Opening it shows a card
  above the nodes with the "source → target" route, the handoff rendered as
  Markdown (headings, lists, inline code; sanitized), and a source footer.
  Platform-written handoffs are dashed with a warning icon and a "平台代写 ·
  上游未提供交接" tag. Empty handoffs show no chip.
- **Home attachments:** adding an image on the home composer at a window height
  that just fits the page no longer brings up a scrollbar. The 120px top gap
  shrinks first (down to 48px) and the column only scrolls after that (#800).
- **Codex login failures:** when Codex rejects or cannot refresh the ChatGPT
  login (CLI `401 Unauthorized` from `api.openai.com`), the Agent node now fails
  on the first failed turn with "Codex 登录已失效或无法刷新，请重新粘贴登录文件"
  instead of re-prompting, reporting "MCP 工具面为空", and auto-retrying. The
  run failure banner links to the project credentials tab.
- **CLI models:** Agent settings, the project shared Agent config, the create
  wizard, and the workflow node inspector pick a model from a dropdown
  (vendor marks, recommended cards, search). Codex also picks a reasoning
  effort. The lists are the CLI's real model IDs. A shared default applies
  only to Agents on the same CLI; an Agent that has not picked its own model
  says it follows the project model (#789, #790).
- **Sandbox lifetime:** a run sandbox stays up by lease (debug after the node
  ends, activity while the terminal, IDE, chat, or preview is in use, preview
  after `set_preview`, and a manual extension) instead of a fixed 30 minutes.
  The sandbox list and console show time left and offer +30 minutes, +2 hours,
  and keep until the run ends. The cap is **Settings → Sandbox recycle →
  Run sandbox max retention** (default 24 hours, 1–168) (#796).
- **Test node:** destroying one node's sandbox no longer revokes MCP for the
  rest of the run, and the test node follows the implement branch instead of
  falling back to `main` (#796).
- **Page Harness images:** an image opened from the Page Harness chat is a
  floating window next to the artifact window, not inside the chat card.
  Opening the artifact after the image offsets it by 36px so both title bars
  stay visible (#795).
- **Project agents:** a workflow created from the baseline binds Agents in
  this project (reuse one with the same name, or create it from the shared
  Agent config). Saving or starting a run rejects an Agent that belongs to
  another project. If the clarify node's sandbox fails to start, the run is
  marked failed. A sandbox config or credential error is not retried. The
  start-run dialog accepts an optional first message (#787).
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  images to `*:2.2.0`.

## 2.1.0 — 2026-10-12

- **MCP tool-list refresh on confirmation:** run-scoped HTTP MCP sessions now
  receive `notifications/tools/list_changed` over SSE when clarification
  confirmation exposes or hides `node_complete`. Reconnecting refreshes the
  current tool list; deleting a session or unregistering a run closes its streams
  (#781).
- **Run canvas:** the run page and version preview always auto-layout and ignore
  saved coordinates. Crowded forward edges stay on a smooth step; only a
  topological back edge whose target sits to the left uses the lower lane, and
  that lane drops below every card it passes. Passed and failed edges keep
  green and red (#782).
- **Project credentials:** a saved row collapses to status, edit, and clear; an
  empty row shows fill. Edit opens the input, save, and cancel on one line, and
  an empty value cannot be saved (#783).
- **App preview:** clicking the noVNC picture takes over. That first gesture,
  including right click, middle click, and touch, is not sent to the remote
  page (#784).
- **Artifacts:** the workflow artifact grid badges fixed sandbox tools apart
  from this run's artifacts, and explains the grid when there are no artifacts
  yet (#785).
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  images to `*:2.1.0`.

## 2.0.0 — 2026-10-09

- **Cursor turns no longer hang on background tasks:** `cursor-agent -p`
  waits for every background shell it started, so a preview server launched
  as a background task kept the turn busy forever. Once the Agent has been
  quiet for `SANDBOX_BG_TASK_GRACE` (default `2m`, `0` disables) with only
  background shells left, the sandbox ends those shells' process groups (only
  ones it can prove belong to the turn's CLI) and the CLI wraps up. A CLI that
  reported its result but has not exited 5s later is killed and the turn still
  succeeds. The liveness watchdog ignores the CLI's CPU/IO while it only waits
  on background tasks. Claude Code, which waits up to 10 minutes on its own,
  gets the same limit through `CLAUDE_CODE_PRINT_BG_WAIT_CEILING_MS` (an
  explicit value wins). The base Agent rule now says to start long-running
  services with `setsid nohup … &`.
- **One VNC desktop per sandbox — breaking route change:** the per-port
  `/preview-vnc/:runId/:nodeId/:port/ws` WebSocket is removed; every viewer
  uses `/sandbox-vnc/:sandboxId/ws`, and the external share page uses one
  desktop ticket per share (`preview-ticket` for `vnc` no longer needs a port).
  The desktop is the Agent's own screen: the platform takes over the browser
  page chrome-devtools MCP drives instead of opening its own tab, and
  connecting never navigates it. `set_preview` switches the desktop to the
  registered port, and port tabs navigate the same desktop. The run page shows
  the desktop as soon as the node has a sandbox, before any port is
  registered. Agents that can `set_preview` now default to `VNC_PREVIEW=1` and
  `BROWSER_MCP=1` (an explicit value wins). Direct-IP preview, the `/preview/`
  HTTP proxy and `preview-api` are unchanged.

- **Agent time limits — breaking config change:** an Agent turn no longer has
  a wall-clock limit. Two limits remain: the node's total time (the canvas
  node **Timeout** field; empty means the platform cap,
  `sandbox.agent_node_hard_cap_hours` / `GRASP_AGENT_NODE_HARD_CAP_HOURS`,
  24 h by default) and the no-activity limit per turn (20 minutes by default,
  **Settings → Sandbox resources**, pinned by `GRASP_CHAT_IDLE_SEC`).
  `sandbox.agent_chat_timeout_seconds` / `GRASP_AGENT_TIMEOUT_SEC` is ignored
  with a startup warning. A running command counts as activity while its
  processes use CPU or do IO, so long builds and test runs are not cut off. An
  Agent that goes quiet or repeats the same tool call 8 times is resumed once
  with a hint, then stopped and retried once in a fresh sandbox.
- **Test review gate:** a test result passes only when every plan coverage
  item cites a case that actually passed; skipped cases need a reason.
  Re-prompts ("nudges") ask the Agent to record what it did not run instead
  of writing placeholder results. The number of nudges is configurable per
  node (**Nudge retries**, default 3).
- **Sandbox exit reason:** when a sandbox dies mid-turn, the node error and
  the retry notice say why, e.g. `沙箱 OOM 被杀(8192MiB)`, instead of only
  `acp connection closed`. Needs the updated sandbox gateway
  (`GET /api/v1/sandboxes/:id/exit`).
- **Work branch names:** implement Agents name branches
  `<type>/<topic>-<run short ID>`, e.g. `fix/agent-liveness-224eb8c7`.

- **Sandbox memory limit setting:** every sandbox the platform creates now
  requests a memory limit from the gateway, 8192 MiB by default (previously
  the gateway default, usually 4096 MiB). Change it under **Settings →
  Sandbox resources** or pin it with `GRASP_SANDBOX_MEMORY_MB` /
  `sandbox.sandbox_memory_mb`; it applies to newly created sandboxes and must
  not exceed the gateway `maxMemoryMB`. Agent node prompts now state the limit
  and ask the agent to run heavy build/test/lint commands one at a time, since
  running them in parallel used to OOM-kill the sandbox and restart the node
  from scratch (seen as `acp connection closed: not connected`).
- **Breaking — one Agent node:** workflows now have seven node types:
  input, output, set variable, branch, Agent, human gate and proposal select.
  The old Agent-like types (Grasp, approve, react, plan, preflight, research,
  proposal, test, review, submit MR, visual, app preview, conditional prompt)
  are removed. An Agent node only picks an Agent, a goal and a timeout; what
  the Agent may do is declared once in its `capabilities` (interaction, review,
  tools, readable artifacts, written products) and edited on the new
  **Capabilities** tab in Agent Studio. Agents that write a test result or a
  review get **Pass** / **Fail** outlets. Workflows that still contain a
  removed type fail validation with "未知节点类型 X", and Agents without
  capabilities fail with "Agent X 未声明能力"; there is no migration, so
  delete and recreate them.
- **Breaking — platform rule overrides removed:** the platform rules settings
  page, the per-Agent platform rules tab and the `/api/platform-rules` APIs are
  gone. Behaviour now lives in each Agent's `AGENTS.md` and skills; the
  platform keeps only its fixed common protocol.
- **Built-in templates:** Clarify, Implement and Test & review replace the
  previous engineer templates. All three can start a preview with
  `set_preview`. Onboarding has four steps (connect, team, workflow preview,
  done) and generates input → Clarify → Implement → Test & review, with Fail
  looping back to Implement.
- **Workflow canvas:** redesigned with autosave, a collapsible palette, a
  slide-out inspector, labelled outlets, inline edge conditions, quick add
  (`/`, Ctrl/Cmd+K, dragging an outlet to empty space, or the + on an edge),
  undo/redo, keyboard shortcuts, 8px grid snapping with alignment guides and
  automatic layout. Run details use the same canvas read-only, follow the
  running node and lay out workflows that have no saved positions.
- **Wording:** "流水线" / "pipeline" is now "工作流" / "workflow" everywhere in
  the product.
- **Direct preview toolbar:** refresh the Pick / Artifact / Chat controls with consistent icons, spacing, states, responsive wrapping, and an accessible custom hint for the original-page preview action.
- **Project credentials UI:** reorganize credentials into API key, Git, SSH, and other sections with responsive cards, configuration summary, and a structured add-credential form.
- **Project credentials:** add a model-provider API Key card with provider/model/API Base/vision settings; keys remain write-only and masked, while routing metadata is injected into OpenCode Runs.
- **Project credentials:** ACP and Git credentials can be managed in project
  credential settings, which take precedence at runtime; compatible
  project/Agent environment variables remain a fallback. Platform service
  configuration keeps its explicit environment > file > defaults precedence.
- **Gate approval chat:** a message that starts while an earlier queued item
  was already trimmed no longer removes the wrong waiting message from the
  queue panel.
- **App preview:** noVNC now keeps one persistent page per sandbox. Reopening
  the preview resumes the same screen without reloading, switching ports
  navigates within that page, and browser logins survive a Chromium restart.
  The viewer starts watch-only, with **Take over** / **Return control**. With
  IP direct preview on, the panel still uses noVNC and adds an "open directly in
  new tab" button. Public share pages behave the same way. The new
  `desktop_idle_ttl_seconds` setting (default 0) can close idle pages.
- **App preview:** the noVNC window shows the browser tab strip and address bar
  again and no longer clips the top of the page. **Cancel annotation** now
  leaves pick mode, and the panel shows a tip if the page did not leave it. The
  watch-only hint is easier to read.
- **App preview:** a watched preview no longer drops after five minutes without
  input. If the connection is closed for inactivity or lost, the panel shows a
  readable reason and reconnects on its own with backoff, waiting until the tab
  is visible again. It does not reconnect when the preview was opened in another
  window.
- **App preview:** `set_preview` now waits briefly for a port that is still
  starting. When the port is unreachable, the error tells the agent what to
  fix, including the address the app actually listens on (for example
  `127.0.0.1` instead of `0.0.0.0`), instead of `Process exited with status 1`.
- **Runs:** a paused node's agent session no longer floods the server log with
  `acp event channel full` warnings, and the platform stops reconnecting to the
  sandbox every two seconds while no turn is running.
- **PM chat:** a reply no longer fails with "connection lost" when the socket
  drops, the tab is refreshed, or a turn runs longer than 90 seconds. The turn
  keeps running on the server; reopening the thread replays it and follows it
  live. Messages sent while PM is busy wait in line, and **Stop** also clears
  the line. A turn cut short by a server restart is marked **Interrupted by
  restart** and can be retried.
- **Agent Studio:** the chat tester and the sandbox console's chat tab keep
  their queue and running reply when the page is refreshed or the connection
  drops. The panel reconnects on its own and picks the reply up where it is,
  and destroying the sandbox stops its queued messages.

## 1.2.1 — 2026-09-28

- **Preview drawer:** compact Page Harness CoCo title bar (grip + PH badge +
  ellipsis name, 48px toolbar) (#672).
- **Direct preview:** keep the drawer ticket across a full-page redirect
  (#670).
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  images to `*:1.2.1`.

## 1.2.0 — 2026-09-28

- **Agent page control:** server bridge, drawer relay, and page executor so
  the agent can drive the preview (#656–#658); prompt and docs (#659);
  page-agent pointer (#660); Pick and Chat stay grey without a live drawer
  ticket (#661); custom no-ticket tooltip (#662).
- **Direct preview:** in-page Pick bar (#646); drawer tickets and chat tokens
  (#649); chat-only drawer (#650); chat drawer opened in a new tab (#651);
  floating chat (#654).
- **Requirement leftovers:** auto-write test/review leftovers to requirement
  drafts (#633); root-cause JSON (#634); leftover drafts are self-contained
  specs (#635).
- **Preview:** noVNC and direct iframes go through the pick proxy (#640);
  share polling no longer trips the public rate limit (#655); app preview
  refits when the viewport grows (#666).
- **Chat:** clear stale busy state so the last turn is not replayed into a
  new bubble (#652); ignore the previous-turn ACP snapshot in the next live
  bubble (#653); confirm-and-advance no longer hides behind a hung sandbox
  turn (#663).
- **Sandbox:** resume a silent turn once before timing out (#667).
- **Inbox:** stop the false pending-update banner when the list is already
  current (#632).
- **Run detail:** stage and Agent sidebar lay flush instead of floating
  cards; artifact tiles fill the stage without rounded corners (#668).
- Floating nav on all routes (#641).
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  images to `*:1.2.0`.

## 1.1.0 — 2026-09-20

- **Preflight node:** env-confirmation Agent node with `ask_form` and vars
  export (#604); create-wizard template dropdown plus PreflightAgent pack
  (#611).
- **Approve identity:** rename the Approve node type to `grasp` so confirm-flow
  uses the canonical type (#607). Grasp/approve Phase1 hides `node_complete`
  until the user confirms (#628).
- **Artifacts:** auto-pin visible products to preview tabs on create/update
  (#602); show agent products, sniff image uploads, and version overwrites
  (#603).
- **Confirm flow:** success overlay with a single-path check draw (#613);
  page-level host and click-overlay fixes (#614, #616).
- **Fix:** one-shot turns end on process exit, not pipe EOF — leftover child
  processes no longer hang the session (#619).
- **Fix:** Plan mermaid diagrams render serially (#622).
- Home pipeline rail rise-on-settle (#621); StatusMetrics run zone routes to
  `/runs` (#612).
- Web polish: artifact version menu, clarify labels, inbox deep-links,
  skip-round placeholder, new-workflow plus centering, brand-purple button
  hover (#608–#610, #615, #617, #618).
- README brand banner / Trendshift badge / QQ community QR (#623, #625);
  ignore the whole `data/` runtime root (#620).
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  images to `*:1.1.0`.

## 1.0.1 — 2026-09-14

- **Fix:** ReAct empty-fail Retry was a dead click — wrappers never forwarded
  `retry-last`; also stop duplicating the optimistic retry slot (#600).
- **Fix:** Persist ACP `error_text` / `prompt_done{failed}` on clarify, open,
  and revise turns so the failure card shows provider errors (quota / 4xx)
  instead of a blank “no output” bubble (#600).
- **Fix:** Keep AppButton slotted inline icons on one row (#599).
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  images to `*:1.0.1`.

## 1.0.0 — 2026-09-14

- First stable public release (not a beta / prerelease tag).
- Hover-ink landing cover on nav and buttons (#593); keep icon/label from
  shifting after left-edge overflow, leave, or Vue class patch (#595–#597).
- Split status bar into Token / run-zone KPI cards (#594).
- Artifacts: pack by run (#586) and page loading states (#588).
- README: demo video, screenshots, star history (#584–#587, #590, #591).
- Replace private/internal host fixtures with example.com (#592).
- Freeze Approve opening hint copy (#589).
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  images to `*:1.0.0`.

## 0.5.4 — 2026-09-13

- Revert high-contrast origin-fill button hover (#576 / #581); restore prior
  button hover styling.
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  images to `*:0.5.4`.

## 0.5.3 — 2026-09-13

- **Fix:** `publish-image` can build again. Web `npm run build` runs the brand
  guard at `../scripts/assert-no-approving-brand.mjs`; the image now keeps
  `web/` and `scripts/` under `/src` so the walk root is the project, not `/`
  (which 404'd on `v0.5.2`, then OOM'd when the script sat at `/scripts`).
- CodeQL on default runners frees unused SDK disk before analyze so incremental
  analysis does not fail the `security` job.
- README (EN / zh-CN) leads with the FSM differentiator: designed
  success / fail / rollback, visual clarify, parallel human gates.
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  images to `*:0.5.3`.

## 0.5.2 — 2026-09-13

- Clear remaining product Approving brand identifiers (storage keys, MIME,
  preview-pick path, doctor header, sandbox prefixes, fixtures) to grasp with
  one-shot read-old-write-new migration; add a CI brand guard. GitHub repo URLs
  are unchanged.
- Clarify composer: unanswered ask_question cards send text/images as a fixed
  three-line skip envelope instead of applying recommended choices.
- ReAct empty/failed idle slots stay visible with a trailing-turn retry; later
  turns hide retry so the API is not called on a buried failure.
- Restore the connecting preview tab with HardLoadLayer; connecting→ready no
  longer flashes HardLoadLayer or the pipeline grid.
- Keep the Run detail canvas/timeline switcher in the left pane (no overlay on
  right-side node tabs).
- Agent Studio: move import / new agent / create-team into the AGENTS list
  header; reclaim vertical space below the org list.
- Settings general no longer duplicates platform rules and integrations cards
  (still reachable via settings subnav).
- High-contrast origin-fill hover on buttons; login tab title waits for locale
  so it shows 登录/Login · Grasp instead of raw i18n keys; zh-CN shared agent
  project tab label is「共享Agent配置」.
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  images to `*:0.5.2`.

## 0.5.1 — 2026-09-13

- **Fix:** Grasp now injects `AGENT_PROVIDER` (and no longer `ACP_BACKEND`) so
  the five backends select the right CLI. 0.5.0 baked `ENV AGENT_PROVIDER=cursor`
  into `universal-sandbox` and only set `ACP_BACKEND`, so claude_code /
  codebuddy / trae / opencode all started Cursor CLI. **The server-side fix
  also works against the already-published `universal-sandbox:0.5.0` image**;
  you do not have to swap the image first.
- The sandbox image no longer bakes `AGENT_PROVIDER=cursor`. Runtime selection
  is `AGENT_PROVIDER` only; the `ACP_BACKEND` env alias is gone.
- Auth chain no longer fails silently: empty keys warn (and generated OpenCode
  `{env:OPENCODE_API_KEY}` without a value errors); dropping a platform-level
  official CLI key logs a WARN; Agent-session and workflow Token merge both
  keep the shared Token when both sides set one; Agent sessions also read the
  project shared workspace auth files; invalid `settings.json` errors instead
  of being overwritten.
- Remove leftover `APPROVING_*` recognition from server and web (no compat
  layer). `git grep APPROVING_` should only hit CHANGELOG and the agent-pack
  guard test. Remove `skill_profile` dual-read / migrate, `cursor/` workdir
  fallback, and gateway `SBGW_IMAGE_TEMPLATE` / `SBGW_IMAGE_MAP` / byProvider
  image resolution.
- Startup logs the SQLite path and whether the file already existed.
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  images to `*:0.5.1`.

## 0.5.0 — 2026-09-12

- **Breaking:** publish one sandbox image `ghcr.io/cocofhu/universal-sandbox`
  instead of per-backend `universal-sandbox-{cursor,claude_code,codebuddy,trae,opencode}`.
  The image preinstalls the five CLIs; runtime `AGENT_PROVIDER` / `ACP_BACKEND`
  selects the live backend. Upgrade pins in `.env` / compose from the old
  per-provider tags to `universal-sandbox:<tag>`. Existing `0.4.0` split tags
  stay on GHCR. `GRASP_SANDBOX_IMAGE_*` remains an optional per-backend
  override.
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  images to `*:0.5.0`.

## 0.4.0 — 2026-09-12

- **Breaking:** remove the approving → grasp compatibility window. The
  control plane no longer reads `APPROVING_*`, rewrites `.env`, migrates
  `approving.db` / `.approving`, aliases `approving-local-demo`, or folds
  leftover Agent / MCP `APPROVING_*` keys and interpolations. Upgrade to
  0.3.17-beta first if you still have old names, then set `GRASP_*` only.
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  images to `*:0.4.0`.

## 0.3.17-beta — 2026-09-12

- Fold leftover `${APPROVING_*}` interpolations in Agent / shared-Agent MCP
  url / headers / env on boot, read, and save. Runtime template vars keep
  `APPROVING_*` aliases so unsaved old templates still resolve until the next
  minor. Run-start sandbox env also denies leftover `APPROVING_*` auth /
  artifact keys.
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  images to `*:0.3.17-beta`.

## 0.3.16-beta — 2026-09-12

- Product wordmark, login/home splash, favicon, default notify prefix, DingTalk
  card title, run-log export header, and docs site brand are Grasp. A stored
  product name of `Approving` falls back to Grasp so upgraded instances do not
  keep the old logo. The Approve node display name is Grasp (type stays
  `approve`).
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  images to `*:0.3.16-beta`.

## 0.3.15-beta — 2026-09-12

- Fold stored Agent / shared-Agent `APPROVING_*` env keys to `GRASP_*` on
  read, save, and boot (the 0.3.14-beta rename left existing
  `APPROVING_CURSOR_API_KEY` rows in Studio). Runtime still accepts the old
  names until the next minor.
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  images to `*:0.3.15-beta`.

## 0.3.14-beta — 2026-09-12

- **Breaking:** rename the public package, image, and env prefix from Approving
  / `APPROVING_*` to Grasp / `GRASP_*`. Go module is now
  `github.com/cocofhu/grasp`; the app image is `ghcr.io/cocofhu/grasp`; compose
  service / binaries are `grasp` / `/app/grasp` / `/app/grasp-server`; default
  SQLite file is `grasp.db`.
- This release auto-migrates old config: the control-plane server rewrites
  `APPROVING_*` keys in nearby `.env` files on boot and still reads
  `APPROVING_*` (GRASP wins when both are set). `./start.sh` only exports
  aliases for compose interpolation. Default `approving.db` / `.approving`
  are renamed when the new path is free. The local-demo gateway key is
  `grasp-local-demo` and still accepts `approving-local-demo`.
- **Next release removes this compatibility.** Update compose, agent env
  templates, and secrets to `GRASP_*` now. Custom agent env that still
  injects `APPROVING_*` will not be dual-emitted into sandboxes.
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  images to `*:0.3.14-beta`.

## 0.3.13-beta — 2026-09-11

- OpenCode models that models.dev does not describe can opt into image input
  with `APPROVING_OPENCODE_MODEL_VISION=1`, so vision models on a gateway are
  not treated as text-only.
- Onboarding, Agent create, Agent meta, and shared Agent show a Vision switch
  for custom vendors and for catalog vendors with a typed-in model.
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  images to `*:0.3.13-beta`.

## 0.3.12-beta — 2026-09-11

- OpenCode's bridge model override now receives the normalized
  `provider/model` value, preventing `--model` from routing slashed upstream
  model IDs to the wrong provider.
- Agent, platform, and browser MCP servers are translated into OpenCode's
  native `opencode.json` `mcp` block; `mcp.json` remains available to the other
  ACP backends.
- Existing user-authored OpenCode configuration is merged without replacing
  user values, and malformed configuration is rejected instead of overwritten.
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  images to `*:0.3.12-beta`.

## 0.3.11-beta — 2026-09-11

- OpenCode custom providers can be named directly (for example
  `tencent-tokenhub`) instead of exposing a `custom/` routing prefix to users.
- Model IDs containing `/` are preserved end to end, so gateway IDs such as
  `deepseek/deepseek-flash` reach the upstream request unchanged.
- Provider and model membership use the same models.dev snapshot as the UI.
  Missing providers receive an OpenAI-compatible adapter; missing models are
  declared without replacing a catalog provider's native adapter.
- Catalog-absent providers require an API Base URL in every save flow.
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  images to `*:0.3.11-beta`.

## 0.3.10-beta — 2026-09-11

- Public beta follow-up on [`v0.3.10-beta`](https://github.com/cocofhu/approving/releases/tag/v0.3.10-beta)
  (relative to `v0.3.9-beta`: PRs #542–#551). Full notes on the GitHub Release.
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  `*:0.3.10-beta`, including `universal-sandbox-opencode` (tag publish does not
  rewrite these files).
- Highlights: Agent create wizards align with onboarding start paths; two-tone
  page slogans; micro-interactions / motion tokens; project Agents onboarding
  embed; global Agents sidebar + `/agents` Studio; home pipeline create entry;
  Agent Git step always shows provider choices.

## 0.3.9-beta — 2026-09-10

- Public beta follow-up on [`v0.3.9-beta`](https://github.com/cocofhu/approving/releases/tag/v0.3.9-beta)
  (relative to `v0.3.8-beta`: PRs #538–#541). Full notes on the GitHub Release.
- Default GHCR pins stayed at `*:0.3.8-beta` until `0.3.10-beta` (OpenCode
  sandbox image was first published on this tag).
- Highlights: OpenCode as fifth ACP backend; Visual `page.html` fidelity;
  from-baseline workflows on home; sidebar ZH copy + chrome motion.

## 0.3.8-beta — 2026-09-10

- Public beta follow-up on [`v0.3.8-beta`](https://github.com/cocofhu/approving/releases/tag/v0.3.8-beta)
  (relative to `v0.3.7-beta`: PRs #531–#536). Full notes on the GitHub Release.
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  `*:0.3.8-beta` (tag publish does not rewrite these files).
- Highlights: StatusMetrics opens `/stats`; home baseline-workflow modal;
  ReAct connecting loader; live run-detail chrome during clarify; public
  approval inbox parity; token analytics stacked-bar dimensions.

## 0.3.7-beta — 2026-09-10

- Public beta follow-up on [`v0.3.7-beta`](https://github.com/cocofhu/approving/releases/tag/v0.3.7-beta)
  (relative to `v0.3.6-beta`: PRs #526–#529). Full notes on the GitHub Release.
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  `*:0.3.7-beta` (tag publish does not rewrite these files).
- Highlights: home pipeline cards show project name; baseline workflow create
  requires a name; Prompts tab no longer false-dirties Agent Studio; unified
  embedded composer toolbar.

## 0.3.6-beta — 2026-09-09

- Public beta follow-up on [`v0.3.6-beta`](https://github.com/cocofhu/approving/releases/tag/v0.3.6-beta)
  (relative to `v0.3.5-beta`: PRs #501–#524). Full notes on the GitHub Release.
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  `*:0.3.6-beta` (tag publish does not rewrite these files).
- Highlights: home Composer run priority; instance brand settings; dashboard
  pipeline menu; workflow create from scratch/baseline; Runs in workspace nav;
  today's tokens in the topbar.

## 0.3.5-beta — 2026-09-09

- Public beta follow-up on [`v0.3.5-beta`](https://github.com/cocofhu/approving/releases/tag/v0.3.5-beta)
  (relative to `v0.3.4-beta`: PRs #494–#499). Full notes on the GitHub Release.
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  `*:0.3.5-beta` (tag publish does not rewrite these files).
- Highlights: first-install agents clone `vars.repos` on every node; default
  workflow shown on Home; floating workspace nav; ReAct stream while still
  replying.

## 0.3.4-beta — 2026-09-08

- Public beta follow-up on [`v0.3.4-beta`](https://github.com/cocofhu/approving/releases/tag/v0.3.4-beta)
  (relative to `v0.3.3-beta`: PRs #485–#492). Full notes on the GitHub Release.
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  `*:0.3.4-beta` (tag publish does not rewrite these files).
- Highlights: Approve `set_preview` live app preview; first-install wizard
  (default team + workflow); integrations in Settings modal; mobile ReviewShell
  drawer fill; pending-queue annotation re-edit.

## 0.3.3-beta — 2026-09-04

- Public beta follow-up on [`v0.3.3-beta`](https://github.com/cocofhu/approving/releases/tag/v0.3.3-beta)
  (relative to `v0.3.2-beta`: PRs #441–#483). Full notes on the GitHub Release.
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  `*:0.3.3-beta` (tag publish does not rewrite these files).
- Highlights: global Token analytics; Agent workspace VCS + file history;
  SSH credentials in Agent meta with pre-clone inject; Plan multi-diagram tabs
  and mermaid validate; composer drafts in IndexedDB; `skill_profile` →
  `agent_profile` with legacy compat.

## 0.3.2-beta — 2026-08-26

- Public beta follow-up on [`v0.3.2-beta`](https://github.com/cocofhu/approving/releases/tag/v0.3.2-beta)
  (relative to `v0.3.1-beta`: PRs #415–#439). Full notes on the GitHub Release.
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  `*:0.3.2-beta` (tag publish does not rewrite these files).
- Highlights: project shared Agent config (+ sandboxEnv migration); project external MCP;
  clarify queue cancel/reorder/edit; notification read prefs / per-run reads; mobile UX;
  Plan data_design hard gate; ACP timeline snapshot; home composer draft.

## 0.3.1-beta — 2026-08-23

- Public beta follow-up on [`v0.3.1-beta`](https://github.com/cocofhu/approving/releases/tag/v0.3.1-beta)
  (relative to `v0.3.0-beta`: CI flake fix #414). Full notes on the GitHub Release.
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  `*:0.3.1-beta` (tag publish does not rewrite these files).

## 0.3.0-beta — 2026-08-23

- Public beta follow-up on [`v0.3.0-beta`](https://github.com/cocofhu/approving/releases/tag/v0.3.0-beta)
  (relative to `v0.2.2-beta`: PRs #385–#412). Full notes on the GitHub Release.
- Default `./start.sh` / `.env.example` / `compose.release.yaml` pins GHCR
  `*:0.3.0-beta` (tag publish does not rewrite these files).

## 0.2.2-beta — 2026-08-21

- Public beta follow-up on [`v0.2.2-beta`](https://github.com/cocofhu/approving/releases/tag/v0.2.2-beta)
  (relative to `v0.2.1-beta`: PRs #327–#384). Full notes on the GitHub Release.
- Pin `./start.sh`, `.env.example`, and `compose.release.yaml` defaults to GHCR
  `*:0.2.2-beta` (tag publish does not rewrite these files).

## 0.2.1-beta — 2026-08-14

- Public beta follow-up on [`v0.2.1-beta`](https://github.com/cocofhu/approving/releases/tag/v0.2.1-beta)
  (relative to `v0.2.0-beta`: PRs #311–#325). Full notes on the GitHub Release.
- Pin `./start.sh`, `.env.example`, and `compose.release.yaml` defaults to GHCR
  `*:0.2.1-beta` (tag publish does not rewrite these files).
- Highlights: 反馈账本与 Agent 总结；GateShare 权限预设；应用预览 IP 直连/取点；
  公开审批滚动与确认态；MCP CAPA 误杀修复；若干 Web UX 修复。

## 0.2.0-beta — 2026-08-13

- Public beta follow-up on [`v0.2.0-beta`](https://github.com/cocofhu/approving/releases/tag/v0.2.0-beta)
  (relative to `v0.1.2-beta`: ~385 commits, PRs through #309). Full notes on the GitHub Release.
- Pin `./start.sh`, `.env.example`, and `compose.release.yaml` defaults to GHCR
  `*:0.2.0-beta` (tag publish does not rewrite these files).
- Highlights: QQ/企微/飞书/钉钉等多渠道与 live 接话；公开审批与分享链路；需求草稿/PRD；
  通知中心与顶栏指标；应用预览/noVNC；工作流收藏与团队模板；大量 Web Loading/布局打磨。

## 0.1.2-beta — 2026-07-31

- Public beta follow-up on [`v0.1.2-beta`](https://github.com/cocofhu/approving/releases/tag/v0.1.2-beta)
  (relative to `v0.1.1-beta`: PRs #143–#151). Full notes on the GitHub Release.
- Pin `./start.sh`, `.env.example`, and `compose.release.yaml` defaults to GHCR
  `*:0.1.2-beta` (tag publish does not rewrite these files).
- Highlights: Gates Inbox 纳入 app_preview 待审批；Inbox 布局/预览预算修复；inspect 可取消；
  revise 失败不再显示 Done；PreviewIssues 冷会话退回；sandbox `/tmp` PVC；Token 实心饼图；
  ArtifactPreview 图片 padding；输出节点 goto 邻接选项。

## 0.1.1-beta — 2026-07-29

- Public beta follow-up on [`v0.1.1-beta`](https://github.com/cocofhu/approving/releases/tag/v0.1.1-beta)
  (relative to `v0.1.0-beta`: PRs #136–#141). Full notes on the GitHub Release.
- Pin `./start.sh`, `.env.example`, and `compose.release.yaml` defaults to GHCR
  `*:0.1.1-beta` (tag publish does not rewrite these files).
- Highlights: Token 按模型统计；审计分页升级；HTML 主产物放大；沙箱环境变量单行启用开关；
  human_gate 冷会话静默；Run 筛选触发文案左对齐。

## 0.1.0-beta — 2026-07-29

- Public beta on [`v0.1.0-beta`](https://github.com/cocofhu/approving/releases/tag/v0.1.0-beta)
  (relative to `v0.0.4-beta`: PRs #113–#134). Full notes on the GitHub Release.
- Pin `./start.sh`, `.env.example`, and `compose.release.yaml` defaults to GHCR
  `*:0.1.0-beta` (tag publish does not rewrite these files).
- Highlights: 评审统一「确认并流转」；澄清/预览流式与刷新续传；桌面 HTML 预览 fillParent；
  项目管理文案；app_preview 纯 ReAct；同项目 agent_profile 约束。

## 0.0.4-beta — 2026-07-28

- Public beta follow-up on [`v0.0.4-beta`](https://github.com/cocofhu/approving/releases/tag/v0.0.4-beta)
  (relative to `v0.0.3-beta`: onboarding bootstrap #109 + pin). Full notes on the GitHub Release.
- Pin `./start.sh`, `.env.example`, and `compose.release.yaml` defaults to GHCR
  `*:0.0.4-beta` (tag publish does not rewrite these files).
- Highlights: 空项目首次上手引导（五步向导 + bootstrap 五 Agent +「快速上手·轻量」；默认 well-known Heroku git）。

## 0.0.3-beta — 2026-07-28

- Public beta follow-up on [`v0.0.3-beta`](https://github.com/cocofhu/approving/releases/tag/v0.0.3-beta)
  (relative to `v0.0.2-beta`: ~43 commits, PRs #62–#106). Full notes on the GitHub Release.
- Pin `./start.sh`, `.env.example`, and `compose.release.yaml` defaults to GHCR
  `*:0.0.3-beta` (tag publish does not rewrite these files).
- Highlights: PM MCP artifact/react/fs；QQ 通知与模板；审计轨迹；TagFilter；澄清/审批流式续传；
  release 持久化 `/app/data` + 按 acpBackend 多镜像；安全/CI（CodeQL、x/net、gateway Dockerfile）。

## 0.0.2-beta — 2026-07-26

- Public beta follow-up on [`v0.0.2-beta`](https://github.com/cocofhu/approving/releases/tag/v0.0.2-beta)
  (relative to `v0.0.1-beta`: ~161 commits, PRs #1–#61). Full notes on the GitHub Release.
- Pin `./start.sh`, `.env.example`, and `compose.release.yaml` defaults to GHCR
  `*:0.0.2-beta` (tag publish does not rewrite these files).
- Highlights: Run delete/cancel/sort + Token KPIs; Board/project Token stats;
  Agent 5-step wizard; PM IM QQ egress + cron UTC fix; Docker/K8s sandbox logs;
  docs `/en` + marketing site; CI coverage gates, e2e, CodeQL/security cleanup.

## 0.0.1-beta — 2026-07-25

- Initial public beta of Approving (MIT, Copyright 2026 cocofhu).
- Strip private registry, Apollo, and k3s preview hosts; default sandbox images
  to `universal-sandbox-*:local` (keep public `github.com/cocofhu` / `ghcr.io/cocofhu`).
- Adopt `APPROVING_*` environment variables, `.approving/` workspace paths, and
  matching binary/image names.
- Remove repository GitLab CI, VitePress docs site, showcases, deploy previews,
  and root selftest scripts. Keep sandbox Git host authorization for GitLab and
  GitHub (`GITLAB_*` / `GITHUB_*` / SSH on Agent meta env).
- Vendor `sandbox-gateway` (control plane + universal sandbox image) into
  `sandbox-gateway/` so a single clone runs via `./start.sh` / `docker compose up`.
- Add GitHub Actions CI, release-smoke, and GHCR publish workflows; root
  community policy files; `GATEWAY.md` and generated `server/CONFIGURATION.md`.
- Chinese README (`README.zh-CN.md`).
