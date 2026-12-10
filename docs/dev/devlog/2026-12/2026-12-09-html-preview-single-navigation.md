# 2026-12-09 HTML 预览切换内容时只导航一次

- 日期：2026-12-09
- 范围：`web/src/components/ui/HtmlPreview.vue`。
- 做了什么：已有尺寸的预览框重新载入时，只有在新内容与框里当前的 `srcdoc` 相同时才先清空再写回；内容不同时直接改值，只触发一次导航。
- 为什么：切换产物版本时，原逻辑先把 `srcdoc` 清空、下一帧再写入新版本，连续两次导航。WebKit 有时在空白文档之后丢掉新文档，预览框停在空白。`artifacts-page-version.spec.ts:20` 在 `mobile-webkit-critical` 上 30 次失败 7 次，失败点均为切换版本后等待框内标记；三库验收中 MySQL 浏览器作业的 WebKit 失败也是这一点。同值时仍先清空，以重新载入隐藏期间被吞掉的文档。 [#1581](https://github.com/cocofhu/grasp/issues/1581)
- 如何验证：修复后同一用例在 WebKit 上 30 次全部通过；`HtmlPreview` 与 `ArtifactPreview` 单测 113 项通过；产物、分享、收件箱、会话工作区相关浏览器用例在 desktop、mobile-webkit-critical、mobile-chromium-critical 上 51 项通过；ESLint 与 `vue-tsc` 通过。
