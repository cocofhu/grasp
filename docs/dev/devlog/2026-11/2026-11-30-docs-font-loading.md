# 2026-11-30（项目站加载时不再跳动：字体预加载与占位）

- 日期：2026-11-30
- 范围：`docs/scripts/layout.mjs`、`docs/scripts/home.mjs`、`docs/scripts/build.mjs`、`docs/site/css/tokens.css`、`docs/site/css/page.css`、`docs/site/js/docs.js`
- 做了什么：
  - 页面头部预加载 Inter 400/600、Geist 和 Fredoka，这些拉丁字体改为 `font-display: optional`，首屏前没到就整页沿用后备字体，不再中途换字重排。中文子集仍用 `swap` 且不预加载，中文字宽一致，换字不改变换行。
  - 搜索按钮直接渲染，不再由脚本取消 `hidden`；无脚本时用 `<noscript>` 样式隐藏，浏览器不支持对话框时脚本隐藏。
  - 构建时为本地 SVG 图片写入固有宽高，图片加载前预留位置。
- 为什么：字体在 CSS 解析后才开始下载，首屏用后备字体绘制后再替换；搜索按钮由脚本显示，把右侧链接推开；图片加载后才撑开高度。
- 如何验证：Chrome Fast 3G、禁用缓存冷加载系统架构页和首页，用 `layout-shift` 观察器记录：改动前头部有偏移，拉丁字体在首屏后 1–2 秒才到；改动后累计偏移为 0，拉丁字体在首屏前就绪，首屏约晚 0.45 秒。全部预加载时首屏晚 0.9 秒，因此中文子集不预加载。`npm run build` 50 页检查通过。
