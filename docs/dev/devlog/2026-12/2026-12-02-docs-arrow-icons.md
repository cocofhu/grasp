# 2026-12-02（项目站箭头改为线条图标，修复手机端结尾排版）

- 日期：2026-12-02
- 范围：`docs/scripts/home-graphics.mjs`、`docs/scripts/home.mjs`、`docs/site/css/site.css`、`docs/site/css/home.css`
- 做了什么：首页链接与按钮里的 ↗，以及「看它怎么工作」的 ↓、Solo 发送按钮的 ↑，改为 `arrow()` 输出的内联 SVG 线条图标，颜色跟随文字。手机上结尾标题缩小、面板内边距收紧，部署命令自动换行。段落、列表和定义说明开启 `text-wrap: pretty`，减少只剩一两个字的末行。
- 为什么：↗ 属于 emoji 字符，iPhone 上字体缺这个字形时会画成彩色 emoji 方块。手机上结尾标题把「上。」挤到第三行，部署命令被截断。
- 如何验证：扫描 `public/` 全部 HTML、JS、JSON、CSS、SVG，可能显示成 emoji 的字符只剩终端示意里的 ✓（U+2713，无 emoji 形式）。用 Playwright 在 390 与 1280 像素下逐页加载全部 62 页，检查横向溢出和标题孤字，均无问题。干净浏览器中首页只下载首页两个中文子集，帮助页才下载帮助子集。`npm run build` 通过。
