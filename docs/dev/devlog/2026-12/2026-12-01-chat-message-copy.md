# 对话消息增加复制按钮

- **日期**：2026-12-01
- **范围**：`web/src/components/chat/ChatCopyButton.vue`（新增）、`web/src/components/chat/ChatMessageMeta.vue`、`web/src/components/run/AgentTimeline.vue`、`web/src/components/run/ChatUserMessage.vue`、`web/src/components/run/GateReactStreamPanel.vue`、`web/src/components/run/SharedAppPreviewChat.vue`、`web/src/locales/{zh-CN,en}/pages.json` 及对应测试。
- **做了什么**：参考 Codex 给消息加复制。Agent 回复底栏改为「复制、统计信息、时间」，整行默认隐藏，悬停回复时淡入（统计面板打开、刚复制、键盘聚焦时保持显示，触屏常显，占位不变）。折叠的回复复制最终答复，未折叠的复制全部消息段落，不含思考和工具调用。用户气泡下方加一行「时间 + 复制消息」，同样悬停显示，复制原始文本（保留 Markdown）。按钮悬停时显示深色提示「复制」/「复制消息」，复制后图标变为对勾并提示「已复制」约 1.5 秒；提示用伪元素绘制，不进入消息文本。复制图标放大到 15px 与信息图标视觉等大，时间下移 1px 与图标居中对齐。`ChatUserMessage` 根节点改为外层容器，气泡样式通过 `bubbleClass` 传入；平台斜杠命令回显用 `copyable=false` 不显示复制。分享预览聊天原来的相对时间行在有文本时不再重复显示。
- **为什么**：用户需要一键复制单条消息，此前只能手动选中文本。
- **如何验证**：`web/` 下 `npm run lint`、`npx vue-tsc --noEmit` 通过；`npx vitest run` 6252 个中 6251 个通过，`collapsedReplySpacing.test.ts` 的浏览器量距用例在全量负载下失败、单独运行 3 次均通过。新增用例覆盖用户消息复制、命令回显不显示、回复复制文本的选择规则。用 Playwright 在演示页实际点击两处复制，剪贴板内容正确，浅色与深色主题截图核对了隐藏、悬停、对齐。
