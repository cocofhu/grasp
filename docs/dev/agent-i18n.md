# 修改 Agent 文案和 API 错误码

平台给 Agent 的默认指令、向导模板、MCP 工具说明和沙箱工具输出统一使用英文。Agent 配置、会话、ACP 启动参数和沙箱环境都不传递语言选项。用户自己的规则、问题和文件原样保留。助手可以按用户要求用其他语言作答。

Web 在「设置」选择界面语言。浏览器通过 `Accept-Language` 声明界面语言，服务端按请求翻译面向用户的诊断参数。界面语言不会改变执行环境。

| 内容 | 修改位置 | 验证重点 |
| --- | --- | --- |
| 内置提示、产物契约和 MCP 工具 | `plugins/<name>/messages/locales/en/` 和 `plugins/<name>/messages/keys.go` | 执行入口显式使用 `lang.EN`。通用提示目录仍须满足双语键和参数校验。 |
| 沙箱进程提示、命令结果和桌面工具说明 | `sandbox-gateway/sandbox/internal/i18n/catalog.go` | 保持格式参数一致，使用英文。 |
| Web 界面 | `web/src/locales/{zh-CN,en}/` | 两份 JSON 对应相同的键和占位符。 |

## 服务端提示词与快照

1. 在相应分组添加两种语言的文本，并在 `plugins/<name>/messages/keys.go` 用 `catalog.Key` 绑定模板。每个插件用 `//go:embed locales` 编入自己的语言目录。`internal/prompts` 只负责读取、校验和渲染。短条目写在 `<分组>.json`。长协议可直接写在 `<分组>/<条目>.md`。例如 `contract/preview.md` 对应 `contract.preview`，迁移已有键时删除 JSON 中的那一项。
2. Markdown 和 JSON 中的模板都按原文编译，保留段首空行和末尾换行。中英文使用相同的参数名。工具名、字段名、枚举值和路径属于协议，两边都按实现原样写。插入错误时把 `error` 本身作为参数传入，让它在渲染时取得读者的语言。
3. 从仓库根目录运行 `go test ./internal/prompts ./internal/i18nguard`。这些测试检查键、模板参数、中英文覆盖、英文中的汉字，以及代码中的中文例外。修改中文原文后先对照修订英文，再运行下面的来源哈希更新命令。它更新 `plugins/<name>/messages/locales/en/.source-hashes.json`，记录英文对应的中文原文版本。仅移动文件且字节相同时，哈希也应相同。

以下命令均从仓库根目录运行。按改动的输出选择对应快照，先查看普通测试报告的差异，再更新并检查 `git diff`。

```sh
go test ./internal/prompts -run '^TestPluginCatalogs$' -update
go test ./plugins/agent-loop/execution/session -run '^TestConversationContextTextMatchesGolden$' -update
go test ./plugins/mcp/host -run '^TestHistoryToolsMatchGolden$' -update
go test ./plugins/mcp/host -run '^TestToolSchemasMatchGolden$' -update-tools
```

快照在各包的 `testdata/conversation_context`、`testdata/history_tools`、`testdata/tool_schemas`，中英文分别存放。去掉更新标志再运行即可校验。工具 schema 的测试还会比较两种语言的字段结构。

## 错误码、日志和存储

面向浏览器的新错误在所属插件的 `errors.yaml` 声明 Go 常量名及接口错误码，例如 [Agent 的声明](../../plugins/agent/errors.yaml)。运行 `go run ./cmd/gen-errcodes` 生成 Go 常量和 Web 清单。重名或重复的接口错误码会使生成失败。用 `apperr.New` 或 `apperr.Wrap` 指定 HTTP 状态、稳定错误码、英文诊断文本与参数，由 handler 的 `writeError` 输出。在 Web 两份 `errors.json` 中添加 `errors.<code>`，参数使用响应中的名称。客户端通过 `web/src/lib/api/apiErrors.ts` 渲染。若这条错误也要由服务端按语言写入记录，两份服务端 `errors.json` 和 `keys.go` 也要登记，使用 `prompts.APIError`。`{{.Detail}}` 在 Web 文案中对应 `{detail}`。

错误码是 `apperr.Code` 类型，只能使用 `codes.go` 中的常量。`auth` 包用 `writeAuthError` 输出。一个码只表示一种含义、只对应一种 HTTP 状态；不同场景的文案不同时，登记不同的码（例如 `github_device_invalid_target` 与 `codex_device_invalid_target`）。页面不要维护自己的错误码列表或在 `pages.json` 中放错误文案，统一用 `codedErrorMessage` 显示服务端带回的翻译。

HTTP 错误和 WebSocket 拒绝帧的 `message` 始终使用英文诊断。`params` 中的可本地化原因按请求语言渲染。用 `apperr.Param(err)` 传入原因时，独立的带码错误会保留错误码和嵌套参数。如果 `%w` 包装增加了上下文，响应会保留外层文字，并按请求语言渲染其中的原因。

```sh
# 从仓库根目录生成并校验 internal/apperr/codes.go 与 web/src/data/errorCodes.generated.json
go run ./cmd/gen-errcodes
go run ./cmd/gen-errcodes -check
go test ./internal/apperr ./internal/prompts ./cmd/gen-errcodes

# web/
npx vitest run src/locales/localeGuard.test.ts
```

平台提示错误使用 `prompts.NewError`。写入日志和会话记录时，通过 `prompts.Message(lang.EN, err)` 或 `prompts.StoredFailureText(lang.EN, err)` 明确语言。保留用户内容和第三方工具返回的原始错误。

## 验证

从根目录执行 `go test ./plugins/agent/onboarding/... ./plugins/mcp/host ./plugins/agent-loop/execution/session`。进入 `sandbox-gateway/sandbox/` 执行 `go test ./internal/i18n`。在两种界面语言下分别核对用户提示和默认英文指令。
