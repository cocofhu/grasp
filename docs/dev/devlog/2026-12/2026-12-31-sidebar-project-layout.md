# 2026-12-31 将项目切换与侧栏工具分成两行

- 日期：2026-12-31
- 范围：`plugins/projects/web/contracts/ProjectSwitch.vue`、`plugins/conversation/web/components/shell/StatusMetrics.vue`、`web/src/components/shell`、`web/src/components/ui/ConversationPickerShell.vue` 和 `web/e2e/projects.spec.ts`。
- 做了什么：移除项目按钮的常驻边框与图标色块，右侧用上下箭头表示可切换。项目名称占一整行，用量、执行中会话、主题和通知排在下方。项目菜单采用单行搜索，保留选中对勾，将两个项目操作并排放在底部。
- 为什么：原来项目名与主题、通知共用一行，长名称容易被提前截断。单独排列项目和全局工具，也能区分项目入口与账号统计。
- 如何验证：浏览器测试覆盖长项目名、共享标识、搜索与切换、用量入口、按钮位置和键盘焦点。在 320 像素宽的抽屉中检查英文状态文字和较长的 Token 数字，并核对明暗主题。
