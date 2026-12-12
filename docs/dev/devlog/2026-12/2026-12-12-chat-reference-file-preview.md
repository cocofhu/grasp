# 2026-12-12 聊天中的产物引用在当前页预览

- 日期：2026-12-12
- 范围：`plugins/reference/web/ReferenceChip.vue`、`web/src/plugins/api/reference-ui.ts`、`web/src/components/run/{ChatUserMessage,ArtifactFilePreview}.vue` 及相关单测、`web/e2e/reference-drag*`、`docs/content/{,en/}guide/concepts.md`、`CHANGELOG.md`
- 做了什么：已发送消息中的产物引用复用聊天附件的预览组件。点击时从引用版本的响应头读取类型和大小，按需获取正文。预览和下载使用同一版本，保留拖拽和修饰键点击链接的行为。
- 为什么：原链接直接在新标签页打开文件，查看图片时会离开对话。消息只带文件名和版本，按版本读取元数据还可以避免误用最新版的文件类型。
- 如何验证：用 Chromium 点击正文中的 PNG 引用，检查图片加载、下载版本、标签页数量和 Esc 关闭后的焦点。单测覆盖 Markdown 预览大小限制、未知二进制文件的下载提示，以及历史消息刷新时保留同一版本的预览、版本变化或移除引用后关闭预览。
