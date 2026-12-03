# 2026-12-03（服务站点归属模型组；CodeBuddy 按站点给模型、Cursor 补齐 GPT-6）

- 日期：2026-12-03
- 范围：`server/internal/modelrouting/`、`server/internal/runtime/model_binding.go`、`server/internal/services/model_connections.go`、`server/internal/clicatalog/`、`server/internal/handlers/cli_catalog.go`、`web/src/components/workspace/ModelConfigurationManager.vue`、`web/src/components/agent/{AgentRuntimeBindings,CliModelSelect}.vue`、`web/src/components/onboarding/OnboardingWizard.vue`、`web/src/lib/agent/cliCatalog.ts`、`web/src/lib/shared/regionPolicy.ts`、`server/README.md`
- 做了什么：
  - 平台凭据的模型组新增 `toolSettings.site`（CodeBuddy：`public` / `internal` / `ioa`；Trae、Kimi Code：`intl` / `cn`）。新建模型组第 2 步选凭据时一并选站点，列表与第 3 步摘要显示站点。`ApplyModelBinding` 用它覆盖 Agent env 中的 `GRASP_*_REGION`；Agent env 里手写的官方变量 `CODEBUDDY_INTERNET_ENVIRONMENT`、`TRAECLI_HOST`（如企业 Trae 域名）仍然优先，与原有「显式官方变量优先」一致；Agent 手动设为 CodeBuddy staging 时，模型组站点为国际站仍保留 staging（staging 走国际站网络环境），其他站点则以模型组为准；未设站点的旧模型组仍读 Agent env。删除创建向导里不再使用的 `selectRegion` / `currentRegion`。服务连接模式与 Agent 引用不接受站点。
  - Solo 启动页、会话模型选择和 `preview_model` 接口按「工具@站点」（`clicatalog.CatalogKey` / `cliCatalogKey`）加载短名单，接口保留模型组的 `site` 字段，避免 iOA 模型组里的模型在 Solo 被判为不可用。
  - 去掉 Agent Studio、新建 Agent 向导和新手引导里的站点选择。
  - CodeBuddy 模型短名单按站点拆分：`GET /acp-backends/codebuddy/models?site=` 返回该站点账号接受的模型，模型组按所选站点加载。原短名单（`claude-4.5-sonnet`、`gpt-5`、`gemini-2.5-pro`、`deepseek-v3.1`、`hunyuan-turbos`）在国内站和 iOA 账号上都返回 `service info not found`。
  - Cursor 短名单按 `@cursor/sdk` 1.4.2 `models.list()` 补上 7 个 GPT-6 模型并对齐顺序。
- 为什么：Key 和站点绑定，一个 Agent 可绑定多个模型组，站点放在 Agent 上无法区分；CodeBuddy 模型组选了短名单里的 `deepseek-v3.1` 后对话直接 400。
- 如何验证：
  - 用 iOA 与国内站 Key 运行 `codebuddy -p --model <不存在的 id>` 取得各账号的模型列表；两站点上不传 `--model`、以及列表中的若干模型均实测回复成功；`default-model` 别名会失败，因此未收录 CLI 帮助中的抽象别名。国际站列表取自 CLI 2.188.0 `--help`，没有国际站 Key 实测。
  - 用 Cursor Key 调 SDK `models.list()` 对比短名单与参数；DeepSeek `/models` 与短名单一致；Kimi Code 提供的 Key 在国内站与国际站均返回认证失败，未能验证；Trae、Claude Code、OpenCode、Codex 未提供 Key。
  - `golangci-lint` v2.12（0 issues）、`go vet ./...`、`gen-configdoc -check`、`go test ./...`、`cover-check-server.sh 90`（90.2%）；`ci` gate 的 actionlint、shellcheck 与两个 Python 回归脚本；web `lint`、`vue-tsc`、`npm test -- --coverage`、`build`、`test:e2e:ci`（三个项目）。本机同时构建沙箱镜像时，`test:e2e:ci` 有用例超时；单独重跑与 `main` 对照（`model-routing.spec.ts:439`、`live-variants.spec.ts:653` 各重复 6 次）两边全部通过。
