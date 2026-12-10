# 2026-12-10（最小构建的 Playwright 冒烟用例，修复无引用插件时输入框消失）

- 日期：2026-12-10
- 范围：`web/src/components/solo/ComposerReferenceChips.vue`、`web/e2e/`、`web/package.json`、`web/src/**/*.test.ts`、`.github/workflows/ci.yml`、`docs/dev/feature-plugins.md`、`CHANGELOG.md`
- 做了什么：
  - #1658 第 3 项。新增 `npm run test:e2e:minimal`，在最小构建中运行登录、Run、Solo 与产物相关的 7 个 Playwright 用例文件，接入 `minimal-feature-build` 作业；需要引用插件的用例用 `e2e/helpers/plugins.ts` 的 `withoutReference` 跳过。匿名分享的浮动对话用例在本地默认构建中也超时，未纳入，仍由默认构建的端到端作业覆盖。
  - 冒烟用例发现核心依赖插件的问题：四个输入框（首页、运行对话、审阅、`ChatComposer`）把 `<textarea>` 作为 `ComposerReferenceChips` 的插槽传入，未选中引用插件时该组件回退为不渲染任何内容的 `EmptyFeature`，输入框随之消失。改为回退到只渲染插槽的组件，并新增单测。
  - 修复后重新核对 #1684 标记的用例：112 处只因输入框缺失而失败，去掉跳过标记；91 处确实需要插件，保留。
- 为什么：最小构建要证明核心不依赖插件；单测只断言了有插件时的界面，没有发现输入框缺失。
- 如何验证：最小选择单测 6,367 个中 6,270 通过、97 跳过；默认选择 6,367 个全部通过；只选引用插件时改动的文件通过；`vue-tsc`、lint 通过。`test:e2e:minimal` 在最小选择下 32 通过、1 跳过（1.1 分钟），默认选择下 33 个全部通过。
