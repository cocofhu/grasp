# 2026-12-03（「电脑」页签启动时不再闪出浏览器工具栏）

- 日期：2026-12-03
- 范围：`web/src/components/run/NovncPreviewPanel.vue`、`web/src/views/SandboxConsoleView.vue` 及对应测试
- 做了什么：
  - `NovncPreviewPanel` 的 `desktopShell` 不再等面板自己的 `useDesktopControl` 首次轮询返回 `mode: 'desktop'`：`computer` 视图（非公开分享票据）默认就是桌面外壳，只有沙箱明确报告 `browser` 时才退回浏览器工具栏。
  - 桌面 dock 在状态未知时只显示控制者，不显示「Agent 空闲 / 运行中」，避免状态到达前误报空闲。
  - 沙箱控制台用 `?tab=computer` 直达时，探测返回前页签栏就显示并选中「电脑」，不再先出现未选中的「浏览器」；探测到浏览器镜像时原有 `onBrowser` 仍会切回「浏览器」。
  - 状态始终拿不到时（旧运行时没有桌面状态接口，或沙箱停止）不再一直停在桌面外壳：`useDesktopControl` 放弃轮询后暴露 `unavailable`，画面已连上但状态仍未知时面板退回浏览器工具栏；画面连上时 `resume()` 重新轮询一次，避免启动期间的失败把桌面镜像误判。`useDesktopImage` 重试用尽时调用新的 `onUnavailable`，控制台据此切回「浏览器」页签。
- 为什么：`isDesktop` 依赖 `status.value?.mode === 'desktop'`，状态请求返回前为 false，面板走 `!desktopShell` 分支渲染后退 / 地址栏 /「打开」「接管」工具栏，与「桌面启动中…」遮罩同时出现，状态到达后再换成 dock，看起来像闪了一个浏览器组件。父级（`ReactArtifactStage` 的 `useDesktopImage`、控制台页签）只在确认桌面镜像后才挂「电脑」页签，面板无需二次等待。
- 如何验证：
  - 新增单测：状态请求挂起时「电脑」视图有 loading 与 dock、无地址栏与 Agent 状态；状态返回 `browser` 时回落工具栏；`?tab=computer` 探测挂起时选中「电脑」。三个用例在去掉修复后均失败。
  - `web/`：`npm run lint`、`npx vue-tsc --noEmit`、`npm test -- --coverage`（577 文件 / 6262 用例，Lines 91.35%）、`npm run build` 通过；Playwright `e2e/console.spec.ts`、`e2e/sandbox-clipboard.spec.ts` 通过。
  - 临时 Playwright 用例把 `/api/sandboxes/42/desktop` 延迟 2.5s，截图确认等待期间只有「电脑」页签与 dock，无浏览器工具栏。
