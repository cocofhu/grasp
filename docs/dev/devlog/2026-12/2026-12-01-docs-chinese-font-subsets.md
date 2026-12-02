# 2026-12-01（项目站中文字体补字，首页围绕「代码和数据不出你的云」重做）

- 日期：2026-12-01
- 范围：`docs/scripts/home.mjs`、`docs/scripts/home-graphics.mjs`、`docs/scripts/build.mjs`、`docs/scripts/subset-chinese-fonts.py`、`docs/site/css/home.css`、`docs/site/css/tokens.css`、`docs/site/css/page.css`、`docs/site/js/home.js`、`docs/site/js/runtime-deck.js`（删除）、`docs/site/assets/fonts/grasp-hans-*.woff2`、`docs/README.md`、`media/screenshots/home.webp`、`home-zh.webp`、`board.webp`、`board-zh.webp`、`README.zh-CN.md`
- 做了什么：
  - 字体：按 `public/` 实际用字重新生成 IBM Plex Sans SC 子集，首页 Regular、首页 SemiBold（标题用，Grasp Chinese Display）和帮助中心 Regular 三个文件，声明都放在 `tokens.css`。`scripts/subset-chinese-fonts.py` 负责生成。构建时读取 woff2 的 cmap，有字不在对应子集里就报错。Inter 500 未预加载且只在首屏以下使用，改为 `font-display: swap`。
  - 首页主张改为「代码和数据，不出你的云。」，浅色、中性底，品牌紫只用于虚线「边界」和少量强调。首屏用一张边界图：你在框外，经界面与 SSH 进入；控制面、沙箱、代码仓库、模型服务、凭据与审计在「你的云」虚线框内。
  - 新增「边界之内」一屏：代码与工作区、运行环境、模型调用、凭据与审计四项，每项对应帮助文档（repositories、gateway、agents-models、tracking）里已有的说法；下面是 8 种编程 Agent、4 类运行环境、MIT 三个事实。
  - 「工作方式」一屏放浅色看板截图，接着是 Solo、应用预览、本地 IDE 三步滚动演示：Solo 为完整会话加终端，IDE 为编辑器加 SSH 终端，删除旧的 SSH 线稿与首屏运行环境卡片（`runtime-deck.js`）。
  - 基础设施图的控制面改为与网关同款的卡片，不再用放大的猫形 Logo；网关卡片固定宽度，「会话与预览」标签不再被遮住。结尾改为虚线边界面板：一条部署命令、部署按钮、帮助中心与「开源 · MIT」。腾讯云 AGS 保留首屏徽标、边界图沙箱节点和网关图 E2B 说明里的接入指南链接。
  - 截图：工作台首页与看板用 `web` 开发服务器加 Playwright 拦截 `/api` 的示例数据重截（亮色，1920×1200，中英文各一张），换上 11-23 之后的新角色。`README.zh-CN.md` 改用中文截图。
- 为什么：旧子集只覆盖首次设计时的文案，缺字退回系统字体，字形和粗细与相邻字不同（例如「腾讯云」）。首页此前像通用模板：主张是功能描述，首屏以线稿和卡通角色为中心，淡紫装饰和小标签过多，没有可核实的依据。
- 如何验证：旧字体下构建报出全部缺字；重新生成后 `npm run build` 62 页通过，`audit:check` 与品牌检查通过。Chromium 中检查中英文首页 1280 与 390 像素：首页只加载首页两个子集，帮助页加载帮助子集；边界图在手机上改为纵向排列；三步演示随滚动推进；各段链接指向已有帮助页。
