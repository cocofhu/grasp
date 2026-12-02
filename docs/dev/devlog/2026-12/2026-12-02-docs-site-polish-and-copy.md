# 2026-12-02（优化官网与帮助中心视觉、去模板化文案并修复多处文档错误）

- 日期：2026-12-02
- 范围：`docs/scripts/build.mjs`、`docs/scripts/home.mjs`、`docs/scripts/layout.mjs`、`docs/scripts/subset-chinese-fonts.py`、`docs/site/css/tokens.css`、`docs/site/css/site.css`、`docs/site/css/home.css`、`docs/site/css/page.css`、`docs/site/assets/fonts/grasp-hans-*.woff2`、`docs/content/**`（全部 60 篇中英文文档）、`docs/reference/server.zh-CN.yml`、`docs/README.md`
- 做了什么：
  - 视觉与样式：将帮助中心与官网配色收敛为中性锌灰开发文档体系（`#18181b` / `#52525b` / `#fafafa` / `#e4e4e7`），品牌紫（`#5b45d6`）仅用于链接、选中态、聚焦环与首屏部署边界线；去除帮助页紫底行内代码、紫边引用块、紫色遮罩及旧版 `home.css` 残留的旋转光晕与重复样式；将帮助首页右侧 3D 堆叠书本插画替换为结构化的 4 行推荐入口面板（`.guide-index`），并用线条 SVG 箭头替换帮助卡片里的裸 `→`。
  - 字体与构建：`grasp-hans-display.woff2`（IBM Plex Sans SC SemiBold 600）覆盖范围从仅首页扩展到全站 `<h1>`–`<h3>`，`build.mjs` 同步校验所有标题用字，并重新生成三份中文字体子集；关闭 MarkdownIt `typographer` 避免技术参数与引号误转；移除文档 `<h1>` 中的 Fredoka 嵌入，保持 Fredoka 仅用于品牌词标。
  - 导航与事实修复：修正 `layout.mjs` 顶栏与页脚链接（页脚「配置项索引」指向 `/help/configuration-reference/`，顶栏 `#solo` 改为「工作方式」/「How it works」）；修复 `contributing.md` 中失效的 `cocofhu/approving` 仓库链接、`repositories.md` 错位锚点（`#secrets` → `#other-options`）、`agent-studio.md` 菜单路径（「设置 → 智能体」）、`en/help/configuration-reference.md` 关于容量与空闲回收仅限 YAML 的错误说法、`en/help/sandbox-lifecycle.md` 缺失的两个 H2 标题与相对链接 `(local-ide.md)`、`en/guide/concepts.md` 缺失的桌面拖拽引用说明、`en/guide/modules.md` 中的 `product` → `artifact`、`tracking.md` 重复的取消状态、`local-ide.md` 显式标题锚点与完整环境变量名、`workflows.md`（中/英）表格中未转义 `||` 导致单元格截断的问题、`home.css` 窄屏 `.boundary__inside` 定位与 `.gate-caption` 换行防重叠，以及 `deploy-kubernetes.md` 生成密钥文件去掉末尾换行符的命令。
  - 文案润色：逐篇润色官网首页与全部 60 篇中英文帮助文档及 `docs/reference/server.zh-CN.yml`，消除翻译腔、AI 模板化口号、零碎短句、未翻译的内部术语（如中文里的 `guest`/`provider`/`override` 与英文部署页的 `Acceptance`）和内部 QA 报告式表述，同时完整保留配置项、命令、限制条件与安全边界。
- 为什么：原帮助中心和部分文案存在较明显的紫色模板感、中英文翻译腔以及少量链接/锚点/内容偏差，影响作为基础设施工程文档的专业度与可维护性。
- 如何验证：
  - `cd docs && npm run build` 与 `FORCE_PROJECT_PAGES=1 BASE_PATH=/approving-pages npm run build` 均通过（62 页生成并校验全部内部链接、锚点与三份中文字体子集完整覆盖，无缺字）。
  - `cd docs && npm_config_registry=https://registry.npmjs.org npm run audit:check` 通过（0 项高危/严重漏洞）。
  - 仓库根执行 `node scripts/assert-no-approving-brand.mjs`、`python3 .github/scripts/test-ci-tool-downloads.py`、`./.github/scripts/actionlint.sh`、`./.github/scripts/shellcheck-error.sh`、`python3 .github/scripts/test-publish-pages.py` 全部通过。
  - 脚本校验 `docs/public/` 62 页无缺失静态资源、无裸 emoji 字符、无丢失的 CSS 选择器，30 对中英文文档锚点完全对齐。
