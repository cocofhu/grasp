# 2026-12-03（Agent 回复过程区参考 Codex 重排）

- 日期：2026-12-03
- 范围：`web/src/components/run/AgentToolGroup.vue`、`web/src/components/run/AgentToolRow.vue`、`web/src/components/run/agentToolRows.ts`、`web/src/components/run/useStepIconMotion.ts`、`web/src/components/run/agentToolGroup.css`、`web/src/components/run/AgentTimeline.vue`、`web/src/components/run/ThinkingBusyCue.vue`、`web/src/components/run/ClarifyThinkingRow.vue`、`web/src/components/solo/SoloSessionPane.vue`、`web/src/locales/*/pages.json` 及相关测试
- 做了什么：
  - 工具调用不再折成「使用了 N 个工具 · 名称…」一行，每条一行「图标 + 一句话」：内置工具完成后读作「已读取 SettingsView.vue」「已列出 web 中的文件」「已搜索“foo”」，进行中读作「正在读取 …」；命令直接显示命令本身，失败时为「命令执行失败（命令）」。文件只显示文件名，完整路径放在悬停提示里。进行中全部平铺；结束后连续的读文件、搜索、列目录合成「已探索 2 个文件 · 1 次搜索 · 2 次列目录」，展开后子行同样带图标。成功调用不挂「完成」，失败的单独一行、标红并展开输出。单行拆成 `AgentToolRow.vue`，行数据在 `agentToolRows.ts`。
  - 过程行（思考、工具）改为 14px 浅色字，行高 32px，图标 16px 并与正文左边缘对齐，每行都带图标（思考用 `brain`）；文件名、命令等对象比动词深一档。正文消息夹在过程行之间时上下各留 6px。「用时」一行同步到 14px，`ClarifyThinkingRow` 和 Solo 面板底部的「Agent 正在处理」（`SoloSessionPane.vue`）改为同一套尺寸，呼吸灯与图标列居中对齐。没有照搬 Codex 把一段操作合并成「编辑了文件读取文件运行了命令」的做法，仍逐条显示对象。
  - 过程行图标有动效：进行中的工具保留自己的图标（终端、放大镜、文件夹等，颜色与对象同为深一档的中性色，不用强调色）并按「该图标动效时长 + 500ms」循环播放，不再统一换成转圈；进行中的思考图标同样循环。实时新到的行、状态变为完成或失败时各播放一次，从历史加载的行保持静止，悬停任意一行播放一次。实现是 `useStepIconMotion.ts` 递增 `Icon` 的 `motionKey`，复用 `icon-motion.css` 已有的单次动效，没有新增关键帧；减少动态效果时由 `Icon` 保持静止。
  - 思考段不再每段都是「图标 + 思考过程 + 已完成」。有 `**标题**` 时折叠行直接显示标题、正文不再重复，否则只显示「已思考」；进行中的段落标题为「思考过程」，宿主没有自己的进行中指示时才加流光；正文限制在 140px 的贴底小窗口里，溢出时顶部渐隐。思考正文开头的 `**标题**` 渲染为加粗小标题。
  - `ThinkingBusyCue` 新增 `lamp` 参数，行内只用流光不画呼吸灯。
- 为什么：用户对比 Codex 截图，认为过程区信息密度低、重复文案多。参考了 Codex 公开的做法：读文件、搜索归为 Explored，命令逐条显示（openai/codex#41893 的 TUI 改动），以及用户反馈「把改过的文件和跑过的命令藏进聚合摘要，就没法监督 Agent」（openai/codex#19891）；思考段进行中用 140px 贴底窗口，结束后折成一行。第一版漏了逐行对照 Codex 截图（子行无图标、动词与路径拼接、等宽字体），按用户反馈补齐。
- 思考标题的来源：用真实 Agent 跑同一个小任务核对了思考文本。CodeBuddy（iOA 与国内版，hy4flash）、DeepSeek Harness、Claude Code 接 DeepSeek、Cursor 的 Kimi K3 与 GLM 5p3 都是英文原始推理，开头多为「The user wants me to…」，没有标题；Cursor 的 GPT 与 Claude 模型不下发思考。只有 OpenAI 推理摘要（Codex，OpenCode 接 OpenAI）以 `**标题**` 开头，所以无标题时不再截首句。智谱 key 余额不足、Kimi key 属于月之暗面开放平台而非 Kimi Code，这两项未测到；没有 OpenAI key，Codex 的真实摘要未测到，分节格式按 `codex app-server generate-json-schema`（codex-cli 0.173.0）核对。
  - Codex 推理摘要分节：`sandbox-gateway/sandbox/internal/provider/codex/events.go` 处理 `item/reasoning/summaryPartAdded`，第二节起先补一个空行；未流式下发的 reasoning 条目各节也用空行连接。此前各节首尾相连，后一节的 `**标题**` 粘在上一段末尾，展开后露出星号。属于运行时包，需随服务端发布。
- 如何验证：`npm run lint`、`npx vue-tsc --noEmit`、`npm test -- --coverage`、`npm run build`；`go test ./internal/provider/codex/`、`go vet`；在本地 Vite 页面上并排渲染新旧 `AgentTimeline`，亮色、暗色、窄栏下分别检查进行中、结束折叠和全部展开三种状态。
