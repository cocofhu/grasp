# 2026-12-23 让 IDE 识别插件前端的导入和类型

- 日期为 2026-12-23。
- 改动涉及 `plugins/tsconfig.json`、`web/tsconfig.json`、`web/package.json`、`plugins/page-harness/web/previewPickScript.test.ts` 和 `docs/dev/feature-plugins.md`。
- 单独打开插件源码时，TypeScript 沿父目录查找项目，无法发现同级的 Web 工程。插件中的 `@/`、Vue 组件和测试模块因此出现导入错误。
- 在 `plugins/` 统一继承 Web 配置并引入环境声明，覆盖各插件的源码和测试。Page Harness 用例改用 happy-dom 的元素和事件类型。`npm run lint` 同时检查插件项目，产品构建仍由产品清单选取入口。
- 用 TypeScript 服务加载 Vue 插件并直接打开插件目录中的文件，检查诊断和定义跳转。在 `web/` 运行 `npm run check:plugins`、`npm run lint`、单测和生产构建。
