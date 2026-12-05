# 2026-12-05（通用图标弃用星形闪光，改为六边形核心）

- 日期：2026-12-05
- 范围：`web/src/lib/icons/definitions.json`、`web/src/styles/icon-motion.css`，以及 `npm run build:live-overlay` 生成的 `web/public/`、`server/internal/handlers/`、`sandbox-gateway/sandbox/internal/previewinject/`、`sandbox-gateway/sandbox/web/static/js/ui/icons.js`
- 做了什么：`sparkles` 图标的几何从「主星 + 副星」四角星闪光改为六边形外壳加实心中心点；动效改为外壳固定、中心点收缩后轻亮一次。图标名不变，所有引用处（工具时间线的通用工具、Live 日志思考、模型选择、自动选择角标、新手向导等）随之更新。
- 为什么：用户反馈该星形图标有问题，要求任何地方都不再使用并重新设计。星形在 14px 下细碎发虚，也是泛滥的“AI 闪光”样式。仓库内已无旧星形路径。
- 如何验证：`npx vitest run src/lib/icons src/components/run/AgentToolGroup.test.ts src/components/workspace/WorkspaceCredentialsPanel.test.ts src/components/agent`（28 个文件全部通过）；`rg "M12 3l1.6 4.4"` 无结果；用 Playwright 渲染 14/16/24/48px 预览目视检查。
