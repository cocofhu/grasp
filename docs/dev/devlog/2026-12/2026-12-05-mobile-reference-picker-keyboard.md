# 2026-12-05（手机上 @ 引用面板不再被键盘挡住）

- **日期** 2026-12-05
- **范围** `web/src/components/solo/ReferencePicker.vue`、`web/src/components/solo/ReferencePicker.test.ts`、`CHANGELOG.md`
- **做了什么** 手机上的引用面板传送到 `body` 用 `position: fixed` 定位，原先用 `window.innerHeight - y` 计算向上展开时的 `bottom`。现在随面板一起渲染一个不可见的 `fixed; inset: 0` 参照框，四个方向的偏移都按它的实际矩形计算。
- **为什么** iOS Safari 弹出键盘后 `window.innerHeight` 只剩键盘上方的高度，而 fixed 元素仍相对完整的布局视口定位，面板底边被算到输入框下方，落在键盘后面，看起来像输入 `@` 没有反应。
- **如何验证** 新增单测模拟布局视口 750px、`innerHeight` 400px、输入框顶部 225px：旧代码面板底边落在 575px，新代码贴在输入框上方。`components/solo`、`lib/solo`、`components/chat` 下的单测、ESLint、`vue-tsc` 通过。用 Playwright 在 iPhone 13 尺寸的 Chromium 中模拟键盘录屏对比修复前后；尚未在真机 iOS 上验证。
