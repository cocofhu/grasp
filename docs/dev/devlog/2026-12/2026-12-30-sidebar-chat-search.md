# 2026-12-30 移除任务列表上方的会话搜索按钮

- 日期为 2026-12-30。
- 范围包括 `plugins/projects/` 的任务树、文案与说明，`plugins/conversation/web/` 的侧栏组件和测试，`web/src/plugins/api/composables/useSidebarNavigation.ts` 以及 `web/e2e/` 的项目和导航测试。
- 移除「搜索会话」按钮、对应的侧栏导航状态和「全部对话」模式。保留「执行中」面板的筛选功能，清空关键词后只显示正在执行的会话。
- 让任务列表紧接分隔线，给任务和会话留出更多空间。
- 在桌面 Chromium、移动端 Chromium 和 WebKit 验证默认任务列表、从「执行中」查找历史会话和按 Esc 返回列表。前端单元测试、类型检查和构建通过。
