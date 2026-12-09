# 2026-12-09（工作区改动改为功能级插件）

- 日期：2026-12-09
- 范围：`plugins/workspace-changes/`、`web/src/plugins/api/`、`web/src/lib/chat/conversationToolbarRegistry.ts`、`web/src/components/solo/SoloSessionPane.vue`、`web/src/components/run/ClarifyChat.vue`、`web/src/views/RunDetailView.vue`、`server/internal/workspacechanges/api/`、`server/cmd/server/main.go`、`plugins.yaml`、`.github/workflows/`
- 做了什么：
  - 新增 `workspace-changes` 插件。前端入口、对话框、diff 高亮和请求客户端从 `web/src/components/changes/` 与 `web/src/lib/api/clients/` 移入 `plugins/workspace-changes/web/`。
  - 前端插件接口新增 `registerConversationWidget`，可在对话工具栏和输入框上方加入组件；宿主上下文改为通用的 `workspace`（会话工作区范围）。同时转出 `featureHttp`、`renderMarkdown`、`codeHighlighter` 和 `ApiSchemas`，插件不再导入核心的请求层和第三方包。
  - Solo、运行详情和澄清对话不再引用工作区改动组件，工具栏从插件登记中取按钮，Solo 输入框上方的最近一轮改动也改由登记提供。
  - 服务端插件向核心 `changesapi.Feature` 槽提供启用标记。组合根在加载插件后再装配捕获，只有该槽有值时才开启轮次快照和查看接口；表、捕获规则、清理和删除仍归 `workspacechanges` 模块。
  - CI 的插件测试改为遍历全部插件，新增该插件的 golangci-lint；最小构建检查任意插件的前端源码。
- 为什么：工作区改动功能边界清楚、可以不选，作为第二个插件检验插件契约是否通用：它同时有工具栏组件、输入框组件和服务端开关，形态与 `@ 引用` 不同。查看接口的处理代码依赖插件路由登记，留待 #1656。
- 如何验证：默认构建下 `vue-tsc`、`npm run lint`、全部前端单测（含插件目录中的单测）、`vite build`、`go test ./...`、插件模块测试、archguard 与 docguard 通过；`GRASP_PLUGINS=plugins.minimal.yaml` 下服务端不链接插件，前端类型检查与构建通过且产物不含插件源码。HTTP 契约金样、三库模式快照和既有测试断言不变。
