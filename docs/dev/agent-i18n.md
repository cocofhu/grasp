# 修改 Agent 文案和 API 错误码

先确定读者。工作流节点和 Solo 会话使用启动时保存的语言。浏览器使用当前界面语言，请求由 `Accept-Language` 标明。历史会话恢复时继续使用原快照。

| 文案出现在哪里 | 修改位置 | 语言与参数 |
| --- | --- | --- |
| 服务端拼装的 Agent 提示、产物契约、MCP 工具说明和返回值 | `server/internal/prompts/locales/{zh-CN,en}/`、`keys.go` | `prompts.Text(l, key, prompts.Args{…})`，Go `text/template` 命名参数，如 `{{.Count}}` |
| 沙箱进程产生的提示、命令结果、桌面工具说明 | `sandbox-gateway/sandbox/internal/i18n/catalog.go` | 同一个 `Key` 在 `zh` 和 `en` 两张表各有一项。`i18n.T(key, args...)` 从 `GRASP_AGENT_LANGUAGE` 取语言。需要 `%w` 时用 `fmt.Errorf(i18n.F(key), err)` |
| Web 界面、浏览器代表用户发给 Agent 的固定文字 | `web/src/locales/{zh-CN,en}/` 下相同的 JSON 文件和键 | vue-i18n 的 `t(key, { count })` 对应 `{count}`。使用新分组文件时，也要在 `web/src/lib/shared/loadLocaleMessages.ts` 两种语言的加载表登记 |
| 角色使命、工作区技能、平台注入的规则 | `server/internal/agentcatalog/internal/app/team_embed/<Role>/workspace/` 与 `workspace.en/`，或 `server/internal/sandboxgw/confighome/skills_embed/` 与其 `en/` | 两套目录用相同的相对路径。向导的节点提示另见 `team_embed/default-workflow.json` 和 `onboarding_names.go` |

重跑向导时，Solo 按 `workspace/AGENTS.md` 全文识别内置模板，并核对 `agent.json` 中的语言。用户改写或删除的说明会保留，只有请求切换已保存的语言时才需要提示。若配置语言与已识别的内置模板冲突，或配置无法解析，完成页会提示用户在 Agent Studio 中检查。早期安装缺少语言字段时，向导可以从任一内置模板识别原语言。若说明也已自定义，则保留并提示。以后修改内置模板时，要考虑旧模板能否继续识别。

Agent Studio 的版本历史只记录 `workspace/`。向导切换语言时会更新 Solo，工作区历史中不会新增版本。例如，从中文切换到英文后恢复旧的工作区版本，`AGENTS.md` 会回到当时的中文内容，目录外的 `agent.json` 仍保存英文设置。此时在 Agent Studio 打开 Solo，核对 Agent 语言和 `AGENTS.md`，按需要调整后保存。

## 服务端提示词与快照

1. 在相应分组添加两种语言的文本，并在 `server/internal/prompts/keys.go` 声明同名键常量。短条目写在 `<分组>.json`。长协议可直接写在 `<分组>/<条目>.md`。例如 `contract/preview.md` 对应 `contract.preview`，迁移已有键时删除 JSON 中的那一项。
2. Markdown 和 JSON 中的模板都按原文编译，保留段首空行和末尾换行。中英文使用相同的参数名。工具名、字段名、枚举值和路径属于协议，两边都按实现原样写。插入错误时把 `error` 本身作为参数传入，让它在渲染时取得读者的语言。
3. 从 `server/` 运行 `go test ./internal/prompts ./internal/i18nguard`。这些测试检查键、模板参数、中英文覆盖、英文中的汉字，以及代码中的中文例外。修改中文原文后先对照修订英文，再运行下面的来源哈希更新命令。它更新 `internal/prompts/locales/en/.source-hashes.json`，记录英文对应的中文原文版本。仅移动文件且字节相同时，哈希也应相同。

以下命令均从 `server/` 运行。按改动的输出选择对应快照，先查看普通测试报告的差异，再更新并检查 `git diff`。

```sh
go test ./internal/prompts -run '^TestTranslationsTrackChineseSource$' -update
go test ./internal/runtime -run '^TestRuntimePromptsMatchGolden$' -update
go test ./internal/soloflow/session -run '^TestSoloContextTextMatchesGolden$' -update
go test ./internal/mcp -run '^TestHistoryToolsMatchGolden$' -update
go test ./internal/mcp -run '^TestToolSchemasMatchGolden$' -update-tools
```

快照在各包的 `testdata/prompts`、`testdata/solo_context`、`testdata/history_tools`、`testdata/tool_schemas`，中英文分别存放。去掉更新标志再运行即可校验。工具 schema 的测试还会比较两种语言的字段结构。

## 错误码、日志和存储

面向浏览器的新错误在 `server/internal/apperr/codes.go` 同时登记常量和 `codes` 清单。用 `apperr.New` 或 `apperr.Wrap` 指定 HTTP 状态、稳定错误码、英文诊断文本与参数，由 handler 的 `writeError` 输出。在 Web 两份 `errors.json` 中添加 `errors.<code>`，参数使用响应中的名称。客户端通过 `web/src/lib/api/apiErrors.ts` 渲染。若这条错误也要由服务端按语言写入记录，两份服务端 `errors.json` 和 `keys.go` 也要登记，使用 `prompts.APIError`。`{{.Detail}}` 在 Web 文案中对应 `{detail}`。

错误码是 `apperr.Code` 类型，只能使用 `codes.go` 中的常量。`auth` 包用 `writeAuthError` 输出。一个码只表示一种含义、只对应一种 HTTP 状态；不同场景的文案不同时，登记不同的码（例如 `github_device_invalid_target` 与 `codex_device_invalid_target`）。页面不要维护自己的错误码列表或在 `pages.json` 中放错误文案，统一用 `codedErrorMessage` 显示服务端带回的翻译。

HTTP 错误和 WebSocket 拒绝帧的 `message` 始终使用英文诊断。`params` 中的可本地化原因按请求语言渲染。用 `apperr.Param(err)` 传入原因时，独立的带码错误会保留错误码和嵌套参数。如果 `%w` 包装增加了上下文，响应会保留外层文字，并按请求语言渲染其中的原因。

```sh
# server/，生成并校验 web/src/data/errorCodes.generated.json
go run ./cmd/gen-errcodes
go run ./cmd/gen-errcodes -check
go test ./internal/apperr ./internal/prompts ./cmd/gen-errcodes

# web/
npx vitest run src/locales/localeGuard.test.ts
```

纯目录错误用 `prompts.NewError`。写英文日志时用 `prompts.Message(lang.EN, err)`，写会话记录时传入该会话的语言。用 `%w` 包装后，渲染会保留外层上下文。外层文字也需要翻译时，使用另一条目录模板包住原错误。

`prompts.Error.Error()` 仍默认返回中文。`engine.sealReplyOutcome` 会把它写入新回复的 `Error` 字段。切换默认语言会改变新存记录的文案，已存的字符串继续保留原文。待这些写入点明确语言或采用错误码后，再评估切换默认值。

## 沙箱、角色包和英文审阅

- 从 `sandbox-gateway/sandbox/` 运行 `go test ./internal/i18n`，验证双语键、`fmt` 格式符的顺序及类型，以及目录外的中文守卫。缺省语言是中文，`GRASP_AGENT_LANGUAGE=en` 选择英文。目录随服务端发布的运行时包分发。
- 从 `server/` 运行 `go test ./internal/agentcatalog/internal/app ./internal/onboarding/... -run 'TestRolePacksHaveEnglishWorkspaces|TestOnboarding'` 和 `go test ./internal/sandbox -run 'TestEnglishPlatformAssetsMirrorChinese|TestEnglishConfigHomeUsesEnglishAssets'`。Web 的 `localeGuard` 另检查双语键、英文例外名单和每个登记错误码的翻译。
- 在 PR 中列出英文改动和对应中文来源，标明「英文待审」。熟悉 Agent 行为的审阅人应对照实际工具 schema、节点判定和角色包，核对必填与可选字段、调用顺序、何时等待用户、成功与失败的路由，以及工作分支与目标分支的方向。记录人工审阅结论后再合并。

## 何时可以删除历史中文匹配

具体退出条件写在 `server/internal/i18nguard/allowlist.json` 各条理由中。失败回复依赖 `Outcome` 和 `FailureKind`，Live 请求依赖可区分缺省和 `false` 的 `LiveTurn`。删除回退前要覆盖仍可读取、恢复或导入的数据，确认历史回放与排队回合已有对应字段，或相关数据已过保留期。

选择卡和跳过回答的前缀仍有当前客户端在写。先让所有受支持的发送端发出结构化类型，再处理历史记录。移除识别代码时一起删除对应名单项，用旧历史样例验证新的读取路径。配置说明、双语角色名等常驻数据仍按各自用途维护。
