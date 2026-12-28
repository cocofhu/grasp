# 修改 Agent 文案和 API 错误码

平台给 Agent 的默认指令、向导模板、MCP 工具说明和沙箱工具输出统一使用英文。Agent 配置、会话、ACP 启动参数和沙箱环境都不传递语言选项。用户自己的规则、问题和文件原样保留。助手可以按用户要求用其他语言作答。

Web 在「设置」选择界面语言。浏览器通过 `Accept-Language` 声明界面语言，服务端按请求翻译面向用户的诊断参数。界面语言不会改变执行环境。

| 内容 | 修改位置 | 验证重点 |
| --- | --- | --- |
| 内置提示、产物契约和 MCP 工具 | `plugins/<name>/messages/locales/en/` 和 `plugins/<name>/messages/keys.go` | 执行入口显式使用 `i18n.EN`。通用提示目录仍须满足双语键和参数校验。 |
| 沙箱进程提示、命令结果和桌面工具说明 | `sandbox-gateway/sandbox/internal/i18n/catalog.go` | 保持格式参数一致，使用英文。 |
| Web 界面 | 宿主用 `web/src/locales/{zh-CN,en}/`，插件用 `plugins/<name>/locales/{en,zh-CN}.json` | 两份 JSON 对应相同的键和占位符。 |

## 插件直接使用独立词典

`kernel/i18n/lang.go` 选择语言，`catalog.go` 读取插件传入的文件并渲染参数。简单文案可以直接放在插件的 `locales/zh-CN.json` 和 `locales/en.json` 中。例如两份文件都定义 `errors.FileTooLarge`，值分别为「最多 {limit} MB」和「At most {limit} MB」。在插件根包使用同一组资源即可。

```go
//go:embed locales
var files embed.FS

var catalog = i18n.MustLoad(files)

func limitText(l i18n.Tag, limit int) string {
    return catalog.Text(l, "errors.FileTooLarge", i18n.Args{"limit": limit})
}
```

词典之间允许重名。语言未设置时使用中文。中英文键不一致会使初始化失败。`catalog.Key` 适合提前检查固定键，`catalog.Text` 适合按名称读取。插件可只维护 Web 文案，无需为用不到的服务端能力嵌入词典。

## 服务端提示词与快照

1. 在相应分组添加两种语言的文本，并在 `plugins/<name>/messages/keys.go` 用 `catalog.Key` 绑定模板。每个插件用 `//go:embed locales` 编入自己的语言目录。`kernel/i18n` 只负责读取、校验和渲染。短条目写在 `<分组>.json`。长协议可直接写在 `<分组>/<条目>.md`。例如 `contract/preview.md` 对应 `contract.preview`，迁移已有键时删除 JSON 中的那一项。
2. Markdown 和 JSON 中的模板都按原文编译，保留段首空行和末尾换行。中英文使用相同的参数名。工具名、字段名、枚举值和路径属于协议，两边都按实现原样写。插入错误时把 `error` 本身作为参数传入，让它在渲染时取得读者的语言。
3. 从仓库根目录运行 `go test ./kernel/i18n ./internal/i18nguard`。这些测试检查键、模板参数、中英文覆盖、英文中的汉字，以及代码中的中文例外。修改中文原文后先对照修订英文，再运行下面的来源哈希更新命令。它更新 `plugins/<name>/messages/locales/en/.source-hashes.json`，记录英文对应的中文原文版本。仅移动文件且字节相同时，哈希也应相同。

以下命令均从仓库根目录运行。按改动的输出选择对应快照，先查看普通测试报告的差异，再更新并检查 `git diff`。

```sh
go test ./kernel/i18n -run '^TestPluginCatalogs$' -update
go test ./plugins/agent-loop/execution/session -run '^TestConversationContextTextMatchesGolden$' -update
go test ./plugins/reference/tools ./plugins/mcp/host -run '^Test(ReadReferenceUsesPluginCatalog|HistoryToolsUseEnglish)$'
go test ./plugins/mcp/host -run '^TestToolSchemasMatchGolden$' -update-tools
```

快照在各包的 `testdata/conversation_context` 和 `testdata/tool_schemas`，中英文分别存放。去掉更新标志再运行即可校验。工具 schema 的测试还会比较两种语言的字段结构。

未启用 Artifact 时，`agent_handoff` 只接收任务。中英文的完整裁剪声明分别保存在 `plugins/mcp/host/testdata/tool_schemas/task-only-handoff/` 下。修改交接参数或说明时，单独核对这两份固定快照，并在 `core-only` 和 `web-without-artifact` 构建中验证。`-update-tools` 只更新启用 Artifact 的完整快照。

## 错误码、日志和存储

[Kernel](../../kernel/errors/errors.yaml) 定义通用分类和每类的兜底文案。插件在自己的 `errors.yaml` 声明业务错误。下面以插件 `knowledge` 为例。

```yaml
DocumentNotFound: {kind: NotFound}
```

运行 `go run ./cmd/gen-errcodes` 后，`plugins/knowledge/api/errcodes` 提供常量 `knowledgecodes.DocumentNotFound`，值为 `Knowledge.DocumentNotFound`。插件根包的 `errors_gen.go` 引入这个包，程序启动时只登记已链接的错误元数据。若供其他插件使用，在 `plugin.yaml` 的 `public` 中列出 `api/errcodes`，在 `architecture.json` 中将这个契约包映射到 `platform`。调用方通过 `requires` 或 `imports` 声明依赖。

```go
return apperr.New(http.StatusNotFound, knowledgecodes.DocumentNotFound,
    "document not found", map[string]any{"id": id})
```

用现有的 `writeError` 或 `writeAuthError` 统一输出。每个错误对应一个 HTTP 状态。已有接口可以显式声明 `code` 以保留原有值，例如 [Agent Loop](../../plugins/agent-loop/errors.yaml) 的 `CommandHasAttachments`。客户端看到的字段如下。

| 场景 | `code` | `id` | `kind` |
| --- | --- | --- | --- |
| 新插件示例 | `Knowledge.DocumentNotFound` | `Knowledge.DocumentNotFound` | `NotFound` |
| 旧接口 | `command_has_attachments` | `AgentLoop.CommandHasAttachments` | `InvalidArgument` |
| 通用回退 | `resource_not_found` | `Kernel.NotFound` | `NotFound` |

`apperr.IsCode` 判断具体错误，`apperr.IsKind` 判断分类。两者都能沿 `%w` 和 `errors.Join` 查找原因。插件可以有同名的本地常量，完整标识和对外的 `code` 必须唯一。外部服务透传的未知错误可能没有 `id` 或 `kind`。

### 翻译放在哪里

- 示例插件在 `locales/zh-CN.json` 写入 `{"errors":{"DocumentNotFound":"文档 {id} 不存在"}}`，在 `locales/en.json` 写入相同键的英文翻译。显式声明旧 `code` 时使用这个旧码作为键。`kernel/errors/locales/` 只放通用文案。
- [Web 构建工具](../../web/vite-plugins/pluginLocales.ts) 从选中插件的 `locales/` 合并 `pages`、`nav`、`route`、`projects` 和 `agentCapabilities`。两个插件可以提供同一页的不同键。重复键、空翻译和占位符差异会被检查拦下。缺少已声明错误的翻译会让构建失败。[客户端](../../web/src/plugins/api/transport/apiErrors.ts) 优先翻译具体错误，遇到未知错误时按 `kind` 查找 `Kernel.<Kind>`，最后使用英文诊断或界面默认提示。
- 服务端需要渲染日志、消息或存储记录时，使用插件自己的 `messages/` 词典。`i18n.MustLoad` 读取嵌入资源，不需要向宿主注册词典。可以用 `catalog.Text(i18n.EN, "group.key", args)`，常用模板则在 `keys.go` 绑定 `catalog.Key`。`i18n.NewError` 保存模板和参数，`i18n.Message` 按读者语言渲染。
- 同时提供 Web 和服务端文案时，在 `messages/locales/<语言>/errors.json` 维护相应的服务端模板。新错误用 `catalog.Key("errors.DocumentNotFound").WithCode(string(knowledgecodes.DocumentNotFound))` 绑定生成的完整错误码，然后调用 `apperr.APIError`。Web 的 `{detail}` 对应服务端的 `{{.Detail}}`。`internal/i18nguard` 核对两端文案、参数和归属。
- HTTP 错误和 WebSocket 拒绝帧的 `message` 使用英文诊断。`params` 中的可本地化原因按请求语言渲染。用 `apperr.Param(err)` 传入原因，独立的带码错误会保留错误码和嵌套参数。如果 `%w` 包装增加上下文，响应保留外层文字，并按请求语言渲染其中的原因。

```sh
go run ./cmd/gen-errcodes
go run ./cmd/gen-errcodes -check
go test ./kernel/errors ./kernel/i18n ./internal/i18nguard ./cmd/gen-errcodes
(cd web && npx vitest run src/locales src/lib/api/httpCore.errors.test.ts)
```

## 验证

从根目录执行 `go test ./plugins/agent/onboarding/... ./plugins/mcp/host ./plugins/agent-loop/execution/session`。进入 `sandbox-gateway/sandbox/` 执行 `go test ./internal/i18n`。在两种界面语言下分别核对用户提示和默认英文指令。
