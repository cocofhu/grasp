# 2026-12-03（重做中英文官网首页）

- 日期：2026-12-03
- 范围：`docs/scripts/home.mjs`、`docs/site/css/home.css`、`docs/site/assets/fonts/grasp-hans-*.woff2`、`CHANGELOG.md`
- 做了什么：将官网首屏改成白底双栏，把部署、工作方式和腾讯云 AGS 接入入口集中在标题下方。用浅紫网格和可随屏幕宽度重排的连线展示浏览器、本地 IDE、Grasp 控制面及云内资源。首屏后直接展示产品看板与工作方式，随后介绍编码工具、部署边界和运行环境。同步中英文文案与中文字体子集。
- 为什么：让访客在首屏理解 Grasp 的自托管方式，并能直接找到部署文档或查看实际产品界面。
- 如何验证：根路径与 `/approving-pages` 子路径均构建通过，各校验 62 个页面。用 Chromium 检查中英文首页在 320 至 1920 像素下的排版、主要入口和无 JavaScript 展示。通过文档 npm 审计、品牌检查、CI 工具下载回归、actionlint、shellcheck 及 Pages 发布传输回归。
