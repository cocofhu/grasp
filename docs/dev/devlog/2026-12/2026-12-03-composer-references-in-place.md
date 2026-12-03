# 2026-12-03（@ 引用嵌在正文原位置，支持复制粘贴）

- 日期：2026-12-03
- 范围：`web/src/lib/solo/useReferenceComposer.ts`、`web/src/lib/solo/referenceTokens.ts`、`web/src/components/solo/ComposerReferenceChips.vue`、`web/src/components/chat/ChatComposer.vue`、`web/src/components/run/ClarifyChat.vue`、`web/src/components/run/ReviewComposer.vue`、`web/src/components/run/ChatUserMessage.vue`、`web/src/views/DashboardView.vue`、`server/internal/services/solo_reference.go`、`docs/content/**/guide/concepts.md`
- 做了什么：
  - 引用重新作为正文里的 `@标签` 区间（token）跟踪：插入、拖入、粘贴的引用落在光标处，随正文编辑平移，任何触及区间的编辑都会移除该引用；发送的正文带 `@标签`，消息气泡按原位置渲染标签（`ChatUserMessage` 已有的 inline 逻辑），只有正文里找不到的引用才显示在气泡上方。澄清对话的气泡同样改为原位渲染。
  - `ComposerReferenceChips` 改为镜像层：复制 textarea 的字体、行高、内边距、换行等排版属性，在 textarea 上方逐字重绘正文，把 token 区间画成标签（图标盖在 `@` 的位置，底色用 box-shadow 外扩，不改变字宽），有 token 时 textarea 自身文字透明，光标、选区、输入法与撤销都仍是原生的。输入法组合期间按 textarea 实时值和 `applyEdit` 平移 token，避免标签错位。
  - token 原子编辑：方向键整体跳过；紧挨着按 Backspace/Delete 整个删除；`selectionchange` 时把落在标签内部的光标移到较近的一侧、把选区扩到完整标签。
  - 复制/剪切：选区含 token 时写入 `text/plain` 与 `application/x-grasp-references`（文本加相对区间），同时在内存里记一份；粘贴时自定义类型与纯文本一致才采用，否则回退到内存里同文本的记录。已发送消息的复制按钮也会记录 token。已引用过、超过 5 个或当前输入框不接受（如 Solo 不能引用自身）的引用保留为普通文字。
  - 输入框里的标签不再有悬停 ×，靠退格/Delete 删除；随之删掉 `useReferenceComposer.drop` 与 `ReferenceChip` 的 `inline` 样式。
  - `ChatComposer` 去掉上一版按引用隐藏占位提示的处理：引用现在总会带正文，占位提示自然消失。
  - Agent 侧引用块提示语恢复为“用户原文中的「@标题」对应下列引用”。
- 为什么：上一版把引用固定在第一行开头，发送后标签与正文分两处显示，无法表达“在这里引用”，也不能随文字复制粘贴。
- 如何验证：`npx vue-tsc --noEmit`、`npm run lint`、`npx vitest run` 通过（`dialogueLintGate` 在全量并行时偶发失败，单独运行通过）；Playwright `reference-drag`（desktop）与 `mobile-browser-contract`（mobile-chromium）通过；`go test ./internal/services/ -run Reference` 通过；临时 Playwright 脚本在 Chromium 中核对了标签与文字在多行换行下对齐、选区高亮、剪切后粘贴恢复两个引用且发送内容正确、消息气泡原位显示标签。
