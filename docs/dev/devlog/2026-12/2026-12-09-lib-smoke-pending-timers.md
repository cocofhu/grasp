# 2026-12-09 lib 覆盖率 smoke 结束时清理残留计时器

- 日期：2026-12-09
- 范围：`web/src/lib/vitest4-lib-export-coverage.test.ts`。
- 做了什么：smoke 测试在 `beforeAll` 中记录用假参数调用导出函数时安排的 `setTimeout`，回调触发时移除记录，`afterAll` 清除仍未触发的计时器后再恢复全局对象。
- 为什么：主题切换安排的 240ms `clearThemeMotionClass` 回调可能在测试环境拆除 `document` 之后才执行，Vitest 捕获 `ReferenceError: document is not defined`，全部用例通过但作业失败。本地一次运行结束时仍有 15 个未触发的计时器。 [#1566](https://github.com/cocofhu/grasp/issues/1566)
- 如何验证：smoke 连续运行 5 次通过，ESLint 与 `vue-tsc` 通过。只改测试代码，生产代码与断言未变。
