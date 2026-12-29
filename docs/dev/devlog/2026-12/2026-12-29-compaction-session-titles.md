# 2026-12-29 压缩期间的会话标题

- 范围包括 `plugins/agent-loop/execution/session`、`plugins/conversation/records/api/turn` 和 `sandbox-gateway/sandbox/internal/provider`。
- 压缩和断线回放只提交压缩结果与回执。普通对话继续按原会话绑定保存标题。
- Codex 在压缩期间也会收到主线程迟到的名称。此时没有普通回复可保存该名称，因而留到下一次普通对话转发。OpenCode 沿用已有的暂存逻辑。Claude Code 和 CodeBuddy 的单次压缩进程忽略标题事件，不因标题切换会话。
- 验证用例在压缩期间插入主线程和子线程标题，核对下一轮收到的标题、原会话 ID、回放后的名称与回执位置。
