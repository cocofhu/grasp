# 2026-12-05（电脑操作类工具改用电脑图标）

- 日期：2026-12-05
- 范围：`web/src/lib/run/toolLabels.ts`、`web/src/lib/run/toolLabels.test.ts`、`web/src/lib/icons/definitions.json`、`web/src/styles/icon-motion.css`、`web/src/components/run/agentToolGroup.css`，以及 `npm run build:live-overlay` 生成的图标副本
- 做了什么：
  - 新增 `computer` 图标：一体机外框 + 底部下巴横线 + 支架，不带鼠标指针，图形在 24 网格内上下居中。悬停时下巴横线从左到右画出一次（520ms），不位移、不做灰色填充。
  - 新增 `computer` 工具类别：chrome-devtools MCP 的浏览器工具、desktop MCP 的键鼠/截图工具和 Claude 的 `computer` 工具，无论是裸名（`fill_form`、`Take Screenshot`）还是带服务前缀（`mcp__chrome-devtools__click`），在工具时间线中都显示该图标；此前它们落入 `other` 或 `mcp`。
  - `.agent-tool-icon` 上移 1px：Inter 字形在行盒中偏上，按盒子居中后 16px 图标比文字视觉中心低约 1–1.5px（实测 terminal/search/brain 等同样偏低）；修正后 computer 图标偏差为 0，其余不超过 0.5px。
- 为什么：用户要求 computer use 类工具使用电脑图标，且不要鼠标箭头、不要位移和灰色动效，并指出图标与文字未对齐。`monitor`（空屏显示器）已用于应用预览，用下巴横线区分「操作电脑」和「打开预览」。
- 如何验证：`web/` 下 `npm run lint`、`npx vue-tsc --noEmit`、`npm test -- --coverage`（581 个文件 / 6311 个用例，含新增分类用例，覆盖 `mcp__files__move_file`、`file_move` 不被误判）、`npm run build`；`server` 的 `go test ./internal/handlers/`、沙箱的 `go test ./internal/previewinject/`；Playwright 以 Inter 12px 按时间线行布局逐像素测量图标与文字的垂直中心。
