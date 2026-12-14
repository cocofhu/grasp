# 2026-12-14 Solo 错误提示中的长网址换行

- 日期为 2026-12-14。
- 范围包括 `web/src/components/solo/SoloSessionPane.vue`、`web/src/styles/chat.css` 和 `web/e2e/mobile-browser-contract.spec.ts`。
- 失败回复中的长网址会越过红框，撑宽整段会话。错误文本现在直接使用 `overflow-wrap: anywhere`，适用于历史和实时回复、会话状态、加载及操作错误。保留原始文本，移除窄屏消息区的横向裁切。
- 在移动版 WebKit 和 Chromium 中检查 320、393 和 760 像素宽的页面。验证长网址和请求编号的每一行都留在红框内，消息区没有横向溢出，宽代码块和表格仍可在各自区域内滚动。
