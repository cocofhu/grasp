# 2026-12-30 打开执行中面板时聚焦会话搜索框

- 日期为 2026-12-30，跟进 #2092。
- 范围包括 `plugins/conversation/web/contracts/SidebarChatSearch.vue`、`plugins/conversation/web/contracts/useConversations.ts`、`plugins/conversation/web/views/ConversationPage.test.ts` 和 `web/e2e/projects.spec.ts`。
- 打开面板时将焦点从关闭按钮移到搜索框，避免按空格或回车误关面板。
- 历史会话搜索直接使用项目的会话列表，删除旧模式遗留的 `isConversationEnded`、`ended` 计算属性与测试模拟字段。
- 在浏览器中先断言搜索框获得焦点，再用键盘输入带空格的关键词、按回车核对历史结果，并按 Esc 返回任务列表。
