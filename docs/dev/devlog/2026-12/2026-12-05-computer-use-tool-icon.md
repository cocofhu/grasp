# 2026-12-05（电脑操作类工具改用电脑图标）

- 日期：2026-12-05
- 范围：`web/src/lib/run/toolLabels.ts`、`web/src/lib/run/toolLabels.test.ts`、`web/src/lib/icons/definitions.json`、`web/src/styles/icon-motion.css`，以及 `npm run build:live-overlay` 生成的图标副本
- 做了什么：新增 `computer` 图标（一体机：屏幕外框 + 底部下巴横线 + 支架，不带鼠标指针，图形在 24 网格内上下居中以对齐文字；悬停时底部下巴横线从左到右画出，520ms；按用户要求不位移、不做灰色填充）。另在 `web/src/components/run/agentToolGroup.css` 给 `.agent-tool-icon` 上移 1px：Inter 字形在行盒中偏上，按盒子居中后 16px 图标比文字视觉中心低约 1–1.5px（实测 terminal/search/brain 等同样偏低），修正后 computer 图标与文字视觉中心偏差为 0和 `computer` 工具类别。chrome-devtools MCP 的浏览器工具、desktop MCP 的键鼠/截图工具和 Claude 的 `computer` 工具，无论是裸名（`fill_form`、`Take Screenshot`）还是带服务前缀（`mcp__chrome-devtools__click`），在工具时间线中都显示该图标；此前它们落入 `other` 或 `mcp`。
- 为什么：用户要求 computer use 类工具使用电脑图标。`monitor`（空屏显示器）已用于应用预览，用底部下巴横线区分「操作电脑」和「打开预览」；按用户要求不使用鼠标箭头。
- 如何验证：`npx vitest run src/lib/run src/components/run`（180 个文件通过，含新增分类用例，覆盖 `mcp__files__move_file`、`file_move` 不被误判）；`vue-tsc --noEmit`、`eslint` 通过；Playwright 渲染 14px 时间线预览目视检查。
