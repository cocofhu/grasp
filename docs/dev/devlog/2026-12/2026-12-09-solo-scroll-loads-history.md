# 2026-12-09（Solo 上滑自动加载更早消息，首屏只取 20 条）

- 日期：2026-12-09
- 范围：`web/src/components/solo/SoloSessionPane.vue`、`web/src/lib/solo/useSoloChat.ts`
- 做了什么：对话区向上滚到距顶部 400px 以内时自动加载上一页历史，并保持阅读位置；「加载更早消息」按钮保留，内容不足一屏时仍可手动加载。每页从 40 条消息减为 20 条（约 10 轮）。跟随底部时不触发，避免打开会话或切换会话时误加载。
- 为什么：轮次多、每轮工具调用多的 Solo 会话首次进入仍要取并渲染 40 条消息的完整时间线，页面卡顿；更早的消息只能点按钮加载。
- 如何验证：`npx vitest run src/components/solo/SoloSessionPane.test.ts src/lib/solo/useSoloChat.test.ts`，新增的滚动用例在未接入滚动处理时失败；`eslint`、`vue-tsc --noEmit` 通过。
