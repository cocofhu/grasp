# 2026-12-31 调整 Agent Studio 的智能体选择器

- 日期为 2026-12-31。
- 范围包括 `plugins/agent/web/views/AgentStudioView.vue`、`plugins/agent/web/components/agent/`、`plugins/agent/web/lib/agent/useAgentStudio.ts` 和 `web/e2e/agent-studio.spec.ts`。
- 旧的图标与名称分散，工具标签也占据顶部空间。现在图标与名称共用一个紧凑的边框，仍可分别操作。手机上点完整显示的名称可切换智能体，名称被截断时点名称查看全文，点箭头切换。
- 顶部移除后端标签。模型选择器对 OpenCode 配置使用连接的服务商图标和模型 ID，保留用户填写的配置名及原有模型绑定。
- 用 Vitest 检查图标、下拉菜单、模型组及保存行为。用 Playwright 在本地构建和模拟配置上检查 320 至 1440 像素宽度、图标保存后刷新、手机切换入口及模型组显示。
