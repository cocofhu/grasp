# 2026-12-09（最小构建运行全部前端单测）

- 日期：2026-12-09
- 范围：`web/src/test/plugins.ts`、`web/src/**/*.test.ts`（30 个文件）、`.github/workflows/ci.yml`、`docs/dev/feature-plugins.md`
- 做了什么：
  - #1658 前端部分。新增 `web/src/test/plugins.ts`，按生成的插件登记给出 `withoutReference`、`withoutWorkspaceChanges`。
  - 最小构建下失败的 213 个用例逐个改为 `it.skipIf(withoutReference)` 或 `it.skipIf(withoutWorkspaceChanges)`（3 个工作区改动入口的用例），断言不变。没有用例因为核心依赖插件而失败：核心组件在没有插件时使用空组件，失败的用例都在断言引用或工作区改动的界面。
  - `minimal-feature-build` 作业的前端步骤从 3 个文件改为运行全部 `npm test`。
- 为什么：最小构建要证明核心不依赖插件；跳过的用例在代码中标明所需插件。
- 如何验证：
  - 最小选择：6,364 个用例中 6,150 个通过，213 个跳过。另有 `dialogueLintGate` 的 1 个用例在整套并发运行时超时，单独运行通过。
  - 默认选择：6,364 个全部通过，0 个跳过，与改动前相同。`vue-tsc --noEmit` 与 eslint 通过。
  - 只选引用插件、只选工作区改动插件：改动的 30 个文件全部通过（分别跳过 3 个、210 个）。
