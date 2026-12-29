# 2026-12-29（在主聊天和侧聊中查看子智能体）

- 日期：2026-12-29
- 范围：plugins/conversation/web、plugins/conversation/locales、web/e2e/projects.spec.ts、docs/content
- 做了什么：按所属回合、子任务和运行 ID 合并实时与历史事件。在回复摘要与当前聊天菜单中打开任务，复用聊天消息、Markdown 和工具步骤。子任务没有输入区，现有侧聊保留独立的发送、历史和草稿。
- 为什么：区分 Agent 原生委派与 Grasp 侧聊，避免把临时任务当成可寻址的会话。收到正式回执后重新绑定任务，重连时保留中断前收到的完整结果。
- 如何验证：在 web 运行 `npm run lint`、`npm test -- --coverage` 和 `npm run build`。用 `npx playwright test e2e/projects.spec.ts --grep 'subagents reuse'` 检查桌面与移动端的任务详情、标签切换、工具步骤、侧聊草稿及刷新恢复。
