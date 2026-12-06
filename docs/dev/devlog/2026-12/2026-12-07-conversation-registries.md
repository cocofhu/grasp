# 2026-12-07（会话与产物预览登记表）

- 日期：2026-12-07
- 范围：`web/src/components/{changes,chat,run,sandbox,solo}`、`web/src/lib/{chat,run}`、运行详情页、`web/eslint.config.mjs`、`web/LIB_DOMAIN_MAP.json`、`docs/content/guide/modules.md`
- 做了什么：接入工具栏、会话面板和产物预览登记表。沿用各场景的组件位置、显示条件、焦点处理和请求接口。
- 为什么：让同类入口由各自的功能登记，复用会话外壳和匹配顺序。
- 如何验证：对照原有视图的表征测试、组件挂载和卸载测试、ESLint 守卫、类型检查、覆盖率、构建与浏览器端到端检查。
