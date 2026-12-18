# 2026-12-17（恢复 Codex 会话时省去历史回传）

- 日期为 2026-12-17。
- 范围为 `sandbox-gateway/sandbox/internal/provider/codex/`。
- Codex 的 `thread/resume` 请求现在带上 `excludeTurns: true`。恢复时只读取线程 ID 和模型。原线程仍保留历史，需要时可分页读取。
- 此前，进程重建时 Codex 会在一行 JSON 中返回全部历史。长对话的响应可能超过 ACP 读取器的 4 MiB 上限，导致连接在下一轮开始前关闭。
- 新增 `TestResumeLongThreadWithoutLoadingTurns`，检查线程 ID、模型和恢复后的下一轮回复。用 Codex CLI 0.177.4 在一轮真实对话上加入 72 轮本地合成历史，恢复响应从 4,772,136 字节降到 2,206 字节。修复后能通过 `thread/turns/list` 读回上一轮，续问时模型也能答对之前约定的口令。
