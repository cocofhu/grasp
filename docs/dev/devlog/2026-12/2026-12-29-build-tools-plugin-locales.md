# 2026-12-29 更新文档动画与 Web 依赖，统一插件翻译合并规则

- 日期：2026-12-29
- 范围：`docs/motion/package*.json`、`web/package*.json`、`web/vite-plugins/pluginLocales.ts`、`web/src/locales/pluginLocales.test.ts`
- 做了什么：纳入 #1796 的依赖更新，将四个 Remotion 直接依赖的版本下限统一到 4.0.552。Web 的 CSS 选择器解析器下限改为 7.1.8，锁定 7.2.1。翻译合并仅扩展目标已有的自有数据分支，新分支使用无原型字典，新增翻译保持可枚举。
- 为什么：#2058 要求同步更新两套构建工具，并确保不同插件扩展同一页面时只读写本次构建的翻译数据。
- 如何验证：在两个目录分别执行 `npm ci` 与 `npm ls semver postcss-selector-parser --all`。在文档动画副本执行 `npm run render -- quickstart-zh`。在 Web 执行翻译合并与热更新测试、`npm run lint` 和 `npm run build`。对照主干，20 个插件的中英文翻译合并结果逐字节一致。
