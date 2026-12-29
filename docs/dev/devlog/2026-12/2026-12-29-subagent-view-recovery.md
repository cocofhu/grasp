# 2026-12-29（恢复中断的主回复并保留子任务阅读位置）

- **日期**　2026-12-29
- **范围**　`plugins/conversation/web/lib/conversation`、`plugins/conversation/web/components/conversation`、`web/e2e/projects.spec.ts`
- **做了什么**　中断后分别检查父回复时间线和子任务内容的完整性，成组恢复正文、步骤与工具。正式回执绑定服务器 ID 时保留本地展示标识。详情和列表只在节点仍挂载且处于活动状态时记录滚动位置。
- **为什么**　历史可能包含更多主回复，实时事件可能包含更多子任务。切换到正式 ID 或临时移出页面也会让读者丢失已打开的详情、筛选范围或滚动位置。
- **如何验证**　在 `web` 运行 `npx vitest run subagents.test.ts ConversationPane.test.ts conversationMessageSync.test.ts`。运行 `npx playwright test e2e/projects.spec.ts --grep "subagents reuse|shared chats open" --project desktop --project mobile-chromium-critical --project mobile-webkit-critical`，检查长回复、展开列表、工具输出与侧聊草稿。
