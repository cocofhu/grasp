# 2026-12-05（前端写死文字进语言包，角色包只留一份）

- 日期为 2026-12-05。
- 范围涵盖 `web/src`（产物视图、批注、页面操作转发、模型路由与思考强度文案、审计、节点默认值、新建 Agent 向导、语言守卫）、`server/internal/handlers/preview-pick.js` 及其两份副本、`server/internal/mcp/page_tools.go`、`server/internal/handlers/page_bridge.go`、`server/internal/services/onboarding*.go`、`agents/`、`AGENTS.md` 与相关文档。
- 发给 Agent 的前端文字：产物视图的批注标签（「概述」「目标 N」「用例 N」等）按界面语言生成，服务端照常写进批注提示词。批注包的 `hardScope` 一直由服务端按节点语言重写，前端不再发送这个字段。新建 Agent 向导生成的规则、Skill、Command 模板按 Agent 语言写入。
- 页面操作：嵌入预览的转发链路（`preview-pick.js` → `embedChat` → `embedPageControl` → `page_bridge.go`）此前只转发 `error`/`note`，丢掉了页面脚本的 `code`/`params`，Agent 在嵌入预览里只能看到「页面没有执行该操作」。现在三段都带上 `code`/`params`。「用户没有开启页面操作」、脚本版本不匹配、脚本被 CSP 拦截改为 `control_off`、`script_mismatch`、`script_blocked` 三个码，由服务端按 Agent 语言写进工具结果；旧服务端仍可显示附带的英文 `error`。服务端渲染参数时跳过空键，避免浏览器传来的空键导致越界。
- 英文默认工作流：Onboarding 和「从默认基线创建」此前只换了名称和 Agent 引用，节点提示词与开始、结束标签仍是中文，英文 Agent 会收到中文任务说明。现在由 `localizeOnboardingGraph` 统一按语言写入，测试断言英文工作流图里没有中文。
- 按错误码判断：启动时缺少必填项（`run_input_required`）和工作区 Agent 导入回滚（`import_rolled_back`）不再匹配中文报错文字，英文界面下也能回到填写表单、不重复前缀。直接调用 `fetch` 的接口改用 `responseError`，带上状态码和错误码。
- 界面文字：版本选择、划选工具条、附件超限、显示名过长、日期、模型「自动」、审计节点名、节点默认值（新节点按界面语言写入）等移入语言包。模型路由文案（157 条）和思考强度名称从 TypeScript 里的中英两份表格移入 `common.routing`、`common.effort`。用户插话的附件行按界面语言生成，与服务端 `SteerText` 共用的用例补上英文。实时预览的整页候选同时识别中英两种摘要。
- 守卫：新增 `web/src/i18nGuard.test.ts`，用 TypeScript AST 和 Vue 模板解析检查非测试代码里的中文字面量（忽略注释）。例外写在 `i18nGuard.allowlist.json`，逐文件列出字面量并写明原因；双语数据文件可用 `*`。失效条目同样报错。
- 角色包：删除 `agents/<Role>/` 下与 `team_embed` 完全相同的拷贝，`agents/pack.sh` 改为从 `team_embed` 打包，新增 `--lang en` 生成英文 ZIP（`language` 为 `en`）。删除同步检查测试，更新 README、帮助文档、`docs/agent/README.md` 和 `AGENTS.md` 中的路径。
- 验证：Go vet、golangci-lint、全量 Go 测试、生成器检查、web 类型检查、eslint、全量 vitest、沙箱网关注入测试；另用真实 DeepSeek 模型做中英双语回归，结果见同日 `2026-12-05-bilingual-real-model-regression.md`。
