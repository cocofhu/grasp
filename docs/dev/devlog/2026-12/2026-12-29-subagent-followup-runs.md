# 2026-12-29（区分同一子线程的多次执行）

- **日期**　2026-12-29
- **范围**　`sandbox-gateway/sandbox/internal/provider/codex`、`sandbox-gateway/sandbox/internal/provider/opencode`
- **做了什么**　Codex 按协作调用 ID 去重，按等待开始时各目标的运行 ID 识别迟到的回执。对已结束的子线程成功派发 `sendInput` 或 `followupTask` 后建立新运行，运行中追加输入沿用原运行。OpenCode 在空闲后按父消息、助手消息和创建时间区分追问与同一次任务的后续步骤。
- **为什么**　Codex 的派发回执可能带有上一次的结果。OpenCode 可能在缺少最终消息时进入空闲。两者都会让旧任务的答案或工具记录出现在下一次执行中。
- **如何验证**　在 `sandbox-gateway/sandbox` 运行 `go test -race -count=1 ./internal/provider/codex ./internal/provider/opencode`。测试覆盖本地 Codex CLI 的协作通知、重复回执、多个等待目标、失败派发、OpenCode 空闲后复用会话及同轮迟到的结果。
