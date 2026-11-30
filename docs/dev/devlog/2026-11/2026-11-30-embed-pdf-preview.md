# 2026-11-30（预览页产物弹窗中的 PDF 无法加载）

- 日期：2026-11-30
- 范围：`web/src/components/run/ArtifactFilePreview.vue`、`web/src/components/run/ArtifactFilePreview.test.ts`
- 做了什么：PDF 预览改为带凭据 GET 原文件，再用同源 `blob:` URL 填入 iframe，切换版本或卸载时释放。图片、音视频仍直接使用原始地址。
- 为什么：原始 PDF 响应带 `frame-ancestors 'self'`。预览页上的产物弹窗是 Grasp 域的 `/embed/.../artifacts`，被预览域框住；浏览器检查全部祖先帧，顶层预览域不同源，PDF iframe 被拦截，显示破损文件图标。`blob:` 文档不受原响应 CSP 约束，服务端仍阻止第三方直接框住原始地址。
- 如何验证：本地 Chrome 复现两层跨源嵌套，直接加载报 `frame-ancestors 'self'` 违规并显示同样图标，`blob:` 方式正常渲染；`ArtifactFilePreview` 等相关 vitest、ESLint、`vue-tsc` 通过。
