# 2026-12-06（Cursor 启动回合时可以停止）

- 日期为 2026-12-06。
- 范围包括 `sandbox-gateway/sandbox/internal/provider/cursorsdk/` 和 `sandbox-gateway/scripts/agent-platform-wire-fixture.test.mjs`。
- Solo 在 Cursor 返回运行句柄前停止时，原先只结束了 Go 端对 `send` 回执的等待。仍在后台运行的回合会占用会话并阻塞下一条消息。
- 现在由当前 `Prompt` 发送取消命令。bridge 等待这一轮的 SDK 句柄并调用 `run.cancel()`，Go 端收到 `run_end` 后结算用量和待重发输入。启动失败会直接解除等待，停止超时则沿用已有的 bridge 回收机制。
- 用延迟 `send` 回执的 Go 测试桥和 SDK 替身复现了原问题。修复后，沙箱 Go 全量测试和竞态检查通过，提前停止的回归用例在竞态检查下连续通过 20 次。用构建出的运行时连接 WebSocket 和 SDK 替身，验证了收到 `run_end` 后才报告停止并结算用量，下一条消息在同一会话完成。
