# 2026-12-02（输入框里的 @ 引用改为同行标签，正文不再插入 @标题）

- 日期：2026-12-02
- 范围：`web/src/lib/solo/useReferenceComposer.ts`、`web/src/lib/solo/referenceTokens.ts`、`web/src/components/solo/ComposerReferenceChips.vue`、`web/src/components/solo/ReferenceChip.vue`、`web/src/views/DashboardView.vue`、`web/src/components/chat/ChatComposer.vue`、`web/src/components/run/ClarifyChat.vue`、`web/src/components/run/ReviewComposer.vue`、`web/src/lib/inbox/useClarifyChat.ts`、`web/src/lib/inbox/useGateApproval.ts`、`server/internal/services/solo_reference.go`、`docs/content/**/guide/concepts.md`
- 做了什么：
  - 选中引用后不再往正文写 `@标题`，键入的 `@查询词` 被删掉，引用只作为标签存在。`useReferenceComposer` 从“正文区间 token”改为普通的引用列表，删掉 `applyEdit`、`removeToken`、`insideToken`。
  - 新增 `ComposerReferenceChips`：标签盖在 textarea 第一行开头，textarea 首行按标签总宽 `text-indent`，看起来与正文同行；第一行给正文留不下约 120px 时标签单独占一行。悬停时图标位置换成 ×，不挤动其他标签；输入框开头按退格删除最后一个标签。
  - 首页、Solo/分享预览（`ChatComposer`）、澄清对话、审批修改四类输入框统一使用该组件。
  - 只带引用、没有正文也能发送：澄清/审批的“有草稿”判断、gate 热修改的 payload 判断都计入引用；发送成功后显式清空引用（以前靠清空正文连带删除 token）。
  - 暗色主题下引用标签加深底色、加细边，已合并 PR 图标改用更亮的紫色（非 scoped 样式块，scoped 里的 `:global(...) .x` 会丢掉后半段选择器）。
  - Agent 侧引用块提示语从“用户原文中的「@标题」对应下列引用”改为“用户随消息附带了下列引用”。
- 为什么：会话标题本身带 `@#1412` 时，输入框里出现 `@@#1412 …`，同一个引用在标签和正文里各显示一遍。改成和 Codex 一样只在输入框里显示一次。
- 如何验证：`npx vue-tsc --noEmit`、`npm run lint`、`npx vitest run` 全量通过；Playwright `reference-drag`、`conversation-workspace`（desktop）与 `mobile-browser-contract`（mobile-chromium）通过；`go test ./internal/services/ -run Reference` 通过；首页与 Solo 会话输入框在亮/暗主题下截图核对。
