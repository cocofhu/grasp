# 2026-12-28 附件 Markdown 预览样式

- 日期：2026-12-28，关联 #2011。
- 范围：`plugins/artifact/web/components/conversation/ArtifactFilePreview.vue` 及同目录测试
- 做了什么：附件预览的 Markdown 容器改用 `.md` 类，与产物面板的预览一致。
- 为什么：原来的 `.md-body` 在仓库中没有任何样式，标题、列表和表格都显示为普通文字。
- 如何验证：`ArtifactFilePreview.test.ts` 按 `.md` 查找渲染结果，改动前会失败。
