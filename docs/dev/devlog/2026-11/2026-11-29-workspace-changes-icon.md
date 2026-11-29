# 2026-11-29（顶栏更改图标）

- **日期** 2026-11-29
- **范围** `web/src/components/changes/WorkspaceChangesEntry.vue`、`web/src/components/chat/ConversationWorkspace.vue`、`web/src/styles/chat.css`、`web/e2e/workspace-changes.spec.ts`、`CHANGELOG.md`
- **做了什么** 将 Solo 和工作流运行详情顶栏的「更改」按钮改为分支图标，沿用对话顶栏的按钮尺寸、悬停和展开样式。按钮名称用于悬停提示和屏幕阅读器。
- **为什么** 让 Solo 顶栏的更改入口与沙箱信息、资源和产物按钮对齐。
- **如何验证** 在 Chromium 中打开 Solo 会话，检查 1440px 和 390px 视口下的图标尺寸、桌面展开样式和 Escape 关闭后焦点回到按钮。`npm run lint`、`npm run build`、`npm test -- --coverage` 和 `e2e/workspace-changes.spec.ts` 的 4 个用例通过。
