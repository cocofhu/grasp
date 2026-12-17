# 2026-12-17（Solo 上下文压缩提示）

- 日期为 2026-12-17。
- 范围包括 `web/src/components/{chat,solo}/`、`web/src/lib/{chat,solo}/`、`web/src/locales/`、`web/e2e/conversation-workspace.spec.ts` 和中英文 Solo 指南。
- 将 `/compact` 提示改为单行分隔线。结合命令记录、执行信息和已保存的回复判断进度，成功后可以展开说明。后续的上下文命令会替换尚未生效的请求。
- 原提示在对话继续后仍显示「已安排」，读者无法判断哪一轮使用了精简上下文。区分排队、执行和成功也能避免把中断的回复显示为已完成。
- 使用 `SoloSessionPane.test.ts` 验证排队、执行、停止、失败、重试和连续命令。使用 Playwright 在 390 像素宽的中文页面和 320 像素宽的英文页面验证历史回放、单行布局、展开详情和按 Esc 收起。
