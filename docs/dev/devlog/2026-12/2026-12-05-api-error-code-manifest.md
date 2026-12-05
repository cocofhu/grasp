# 2026-12-05（按错误码清单识别已迁移的接口错误）

- 日期为 2026-12-05。
- 范围涵盖 `web/src/lib/api/apiErrors.ts`、`server/internal/apperr`、`server/internal/services/solo_commands.go`。
- 前端只有在错误码属于 `errorCodes.generated.json`、且响应带 `message` 时，才使用 `errors.<code>` 译文；不再根据 `message` 与 `error` 是否相同来推断响应格式。旧接口的响应不带 `message`，其中工件编辑的 `session_busy` 与 Solo 停止的同名错误码含义不同，因此继续走原来的查找路径。
- `apperr` 增加测试，检查 `codes.go` 中声明的每个常量都出现在 `Codes()` 里，避免新错误码漏掉译文检查。
- Solo 命令校验改用 `apperr.Wrap` 保留 `chatcmd` 的原始错误，外层可以用 `errors.Is` 识别，错误文字不变。
- 验证覆盖：不在清单里的错误码保留服务端原文、同名旧错误码保留旧文案、常量与清单不一致时测试失败、四种命令错误的错误码和原始错误；Go 全量测试与前端 6,283 项测试通过。
