# 2026-12-02（Agent Studio MCP 配置页布局整理）

- 日期：2026-12-02
- 范围：`web/src/components/agent/AgentMcpPanel.vue`、`web/src/locales/`、`web/src/views/AgentStudioView.test.ts`、`CHANGELOG.md`。
- 做了什么：MCP 表单内容限宽为 `max-w-3xl` 并居中显示。每个服务改为卡片，标题栏放服务名、传输方式和删除按钮。URL 和启动命令输入框补上字段标题，新增文案 `mcp.urlLabel` 和 `mcp.commandLabel`。没有可添加的预设时，「快捷添加」整行隐藏。输入框、传输方式下拉框和删除按钮统一为 32px 高；原始 JSON、帮助、快捷添加和添加服务等小按钮统一为 24px 高；字号统一为 12px，服务名为 13px。下拉框高度只在本面板内用 scoped 样式覆盖，没有改动公共组件 `AppSelect`。
- 为什么：宽屏下输入框横向铺满整页，服务之间只有一条细线分隔，不容易分清字段属于哪个服务；同一行的控件高度分别是 30px、36px 和 28px，字号也混用了 11px、12px 和 13px。
- 如何验证：ESLint、`vue-tsc --noEmit` 和生产构建通过。Web 全量单测 6272 项中 6270 项通过。失败的两项里，一项断言了快捷添加按钮的旧样式，已经同步更新；另一项 `collapsedReplySpacing` 只在全量运行时超时，单独运行通过，在 main 上单独运行也通过。在 Chromium 1440 宽浅色主题下逐个测量了控件高度，并截图对比了改前和改后。
