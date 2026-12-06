# 2026-12-05（handler 层接口错误改为错误码）

- 日期为 2026-12-05。
- 范围涵盖 `server/internal/handlers`（分享页、嵌入页、Live、访客、复审会话、版本记录、沙箱代理、健康检查）、`services/workspace_vcs*.go`、`lang`、`web/src/lib/composables/useShutdownState.ts`。
- 公开页面的错误统一经 `writePublicError` 写出 `{code, error, message, params}`；拆分后的新码（如 `share_reply_denied`）通过 `publicLegacyCodes` 在 `error` 字段保留旧值，旧版前端读到的内容不变。登录限流、嵌入页 CSRF、访客缺失、不支持的操作等此前只回错误码的响应也补上英文 `message`，浏览器据此翻译。
- `writeErrorStatus` 对带错误码的 5xx 同样记录日志。
- 版本记录：删除「保存说明必填」的校验和「Studio 保存」「基线」「回滚到 sha」等默认文字，说明可以为空，界面按来源标注；回滚目标本来就记录在 `Changes` 里。
- 沙箱代理不可达页面按 `Accept-Language` 选择语言（`lang.FromAcceptLanguage`），参数转义后填入目录里的页面模板。
- 关机状态提示只用前端文案，`ShutdownHealth` 去掉 `message` 字段。
- 验证：handler 测试、Go vet、golangci-lint、web 类型检查与 vitest；`i18nguard` 基线 `handlers` 降到 1。
