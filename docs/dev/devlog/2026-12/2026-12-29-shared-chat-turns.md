# 2026-12-29（共享会话在统一消息列表中显示发送人）

- **日期**　2026-12-29
- **范围**　`plugins/conversation/web/components/conversation`、`plugins/conversation/locales`、`web/e2e/projects.spec.ts`
- **做了什么**　将项目消息的发送人标识放在 `ConversationTurns` 的用户消息内，保留 `ConversationPane` 的共享提示、沙箱权限判断及子智能体入口。合并两组中英文文案和浏览器用例。
- **为什么**　主聊天、侧聊和子智能体共用消息列表。旧的逐条渲染模板移出父组件后，共享历史仍需显示每条消息的实际发送人。
- **如何验证**　运行聊天组件、状态同步和侧聊测试。使用桌面 Chromium、移动 Chromium 和移动 WebKit 核对双发送人历史及刷新、子智能体切换和侧聊草稿保留。
