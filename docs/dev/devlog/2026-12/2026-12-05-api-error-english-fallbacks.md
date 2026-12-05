# 2026-12-05（已迁移错误码改用英文兜底文字）

- 日期为 2026-12-05。
- 范围涵盖 `server/internal/services` 中已迁移错误码的 33 处中文兜底文字和 4 处 Solo 命令错误、`server/internal/handlers/errors.go`、`handlers/run.go`、`handlers/app_preview_share.go`、`server/internal/apperr/codes_test.go` 和 `web/src/lib/inbox/embedChat.ts`。
- 已迁移错误码的界面文案只维护在 `web/src/locales/*/errors.json`。服务端 `message` / `error` 改为英文诊断文字，供日志、直接调用接口的程序和未刷新的旧前端使用。Solo 命令错误继续包装 `chatcmd` 原始错误，`chatcmd` 自身的中文不变，因为工作流复审仍直接展示它。
- 新增 `writeErrorStatus`：有错误码时使用错误自己的状态码，否则按调用方给的状态码返回 `{"error"}`。只有 5xx 会附加到 `c.Errors`，与 `errorLogger` 不记录 4xx 的约定一致。启动 Run 和分享页发消息原来把错误原文写进 `error`，会让速度档位、仓库目录和引用相关的已迁移错误绕过翻译，现在改用它；启动 Run 保留原有的 `c.Error` 记录。
- 预览页对话抽屉的请求改用 `publicShareErrorText`：已迁移错误码按界面语言显示，旧格式把代码放在 `error` 里的响应（如 `csrf`）使用已有译文，无错误码的错误显示原文；抛出的错误同时带上 `params`，供 `soloErrorText` 使用。
- `/v1` 对外接口和 `chatcmd`、引用搜索分区的错误不在本次范围。
- 新增静态检查：凡是参数里引用了 `codes.go` 错误码常量的调用，都不能出现中文字符串字面量。
- 验证覆盖：静态检查（临时写回一句中文时报出文件和行号）、`writeErrorStatus` 的有码与无码分支、抽屉错误的中英渲染与旧格式兼容、命令错误的原始错误链；Go 全量测试、前端 lint、类型检查和 6,286 项测试通过。
