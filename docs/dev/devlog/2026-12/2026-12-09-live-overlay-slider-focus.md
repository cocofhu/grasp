# 2026-12-09 Live 浮层重新渲染参数行时保留滑块焦点

- 日期：2026-12-09
- 范围：`web/src/liveoverlay/{overlay.ts,overlay.test.ts}` 及同步生成的 `web/public/live-overlay.js`、`server/internal/handlers/live-overlay.js`、`sandbox-gateway/sandbox/internal/previewinject/live-overlay.js`。
- 做了什么：浮层替换切换条和参数行的 HTML 时，如果焦点在被替换的参数控件上，替换后把焦点交给同一参数（步进按钮还要求同一选项）的新控件。
- 为什么：调整滑块只更新视图状态，不立即重新渲染；每秒一次的挂载检查随后用新值渲染参数行，旧滑块被替换，焦点丢失。此后按方向键会被浮层当作切换候选。用户用键盘连续调节时会遇到；浏览器用例 `live-variants.spec.ts:261` 的两次按键跨过这次替换时，第二次按键把候选从 2 切到 3，即 #1569 的失败现场。 [#1569](https://github.com/cocofhu/grasp/issues/1569)
- 如何验证：新增单测在修复前复现焦点变为 `null`，修复后焦点留在新滑块上，方向键不再切换候选；浮层 46 项单测、lint、`vue-tsc`、`internal/handlers` 测试通过；`live-variants.spec.ts` 完整运行，以及 `:261` 在 6 个 CPU 满载进程下单 worker 重复 20 次通过。完整运行中 `:653` 一次超时，在本分支与基线各单独重复 5 次均通过，与本改动无关。
