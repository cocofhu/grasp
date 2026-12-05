# 2026-12-05（Solo 与仓库错误全部登记错误码）

- 日期为 2026-12-05。
- 范围涵盖 `server/internal/apperr/codes.go`、`server/internal/services` 中全部带码错误、`server/internal/runtime/chat_route.go`、`web/src/locales/*/errors.json`、`web/src/locales/*/pages.json` 和 `web/src/lib/solo/soloErrors.ts`。
- 上一批只迁移了 32 个错误码。剩余 39 处调用手写了 12 个错误码，另有 `pause_pending` 借用网关协议常量、2 处 `&SoloError{}` 字面量写了 `sandbox_limit`，兜底文字全是中文，其中多个码在不同位置表示不同情况。现在 `services` 中所有带码错误都使用 `apperr` 常量，目录共 60 个错误码，界面译文只保留在 `errors.json`。
- 拆码原则是一个码对应一种情况和一种处理方式，动作由界面上下文表达：`session_not_running` 和 `agent_not_found` 在停止、恢复、重启时含义相同，保持一个码；删除仍在运行的会话需要先关闭，单独为 `session_close_required`；`reference_*`、`model_unavailable`/`configuration_unavailable`、`session_*`/`visit_*` 按实际情况拆开。前端只按 `pause_pending` 和 `sandbox_limit` 做特殊处理，这两个码保持不变。
- 仓库凭据错误按 `runtime` 的四种原因给出独立错误码，原来只有中文界面能看到原因。`wake_failed` 和 `sandbox_limit` 把原因和上限作为参数传给译文。被包装的原始错误继续可用 `errors.Is` 识别。
- `model_switch_failed` 原先在 `runtime` 和 `services` 中重复定义三次（其中一处未被使用），现统一为 `apperr.ModelSwitchFailed`；推送给 Solo 的兜底文字改为英文。
- `pages.solo.errors` 的 8 条译文全部并入 `errors.json`，`soloErrorText` 只查 `errors.<code>`。
- `sandbox.PausePendingCode` 是网关协议常量，与界面错误码 `apperr.PausePending` 分开保留。
- 新增两条静态检查：`services` 中 `soloErr` / `soloErrParams` / `soloWrap` 不得使用字符串错误码或中文兜底文字，也不得直接构造 `SoloError`；整个 server 模块直接调用 `apperr.New` / `apperr.Wrap` 时不得使用字符串错误码。逐条用临时违规代码验证了报错位置。
- 验证覆盖：凭据四种原因的错误码、引用与访问模型的新错误码、按错误码而非中文文字判断的测试；Go vet 与全量测试、前端 lint、类型检查和 6,286 项测试通过。
