# 2026-12-05（Solo 与沙箱的状态文字按 Agent 语言生成）

- 日期为 2026-12-05。
- 范围涵盖 `server/internal/services` 中 Solo、沙箱和 GitHub 引用相关文件，`chatsession`、`sshgateway`、`apperr`、`prompts`（新增 `status.json`、`errors.json`、`ssh.json`）、`engine/review_session.go`、`handlers/ws.go`，以及 web 的引用选择器和复审拒绝帧处理。
- 规则：只走接口的错误用 `apperr` 错误码，英文兜底，浏览器翻译；平台写进记录的文字按记录所属 Agent 的语言生成，Solo 用会话语言，工作流沙箱用节点语言，多节点共用的沙箱在节点语言一致时用该语言，否则用默认语言。
- 既可能返回给接口、又可能写进记录的沙箱错误用 `prompts.APIError` 生成：错误码就是 `errors.json` 的键名，`apperr.Error` 新增 `Text(lang)`，写记录时由 `failureText(l, err)` 按语言渲染并截断到 500 字节（按字符边界）。`TestErrorsCatalogMatchesWebCopy` 保证服务端 `errors.json` 与前端同码文案逐字一致，且每个键都是已注册的错误码。
- 只写进记录的错误（切换编码工具失败的三种结果、上下文交接保存失败等）用 `prompts.NewError`，不注册错误码；此前为它们注册的 10 个码已删除。
- `appendSystem(id, key, args)` 按会话语言写系统消息；`models.SoloSession.Language()` 取代各处重复的语言换算；`SandboxService.Language(id)` 同时供 SSH 网关使用。
- `chatsession.Config` 的 `FullError string` 改为 `Full error`，Solo、复审、澄清队列各有错误码；新增 `Language`，失败回合的错误帧按会话语言渲染。WebSocket 拒绝帧经 `errorFrame` 带上错误码和参数，前端用 `apiErrorText` 翻译。
- `Wake` 遇到已带错误码的错误直接返回（如 `sandbox_recovery_failed`），不再把原因拼进 `wake_failed`。
- GitHub 引用：错误码与领域原因分开（`TextCode` / `Reason`），提示改为常量，由前端翻译。
- SSH 网关：授权通过前的拒绝信息用默认语言，避免泄露沙箱是否存在；授权后连接失败按沙箱语言提示。
- 验证：Go vet、golangci-lint、全量 Go 测试、web 类型检查与 vitest；`i18nguard` 基线 `services` 176→96，`sshgateway`、`chatsession` 清零。
