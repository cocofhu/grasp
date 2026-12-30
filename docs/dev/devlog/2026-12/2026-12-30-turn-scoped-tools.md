# 2026-12-30 连续对话复用 Agent 进程并逐轮授权平台工具

- 日期为 2026-12-30。
- 范围包括 `sandbox-gateway/sandbox/internal/{service,provider,projectchat,router}`、`sandbox-gateway/scripts`、`plugins/sandbox/{gateway,manager}`、`plugins/agent-loop/execution/session`、`plugins/conversation` 和 `web/e2e`。
- 运行时依次检查进程生命周期、配置、工具调用方式和客户端健康状态。Codex 按原生线程与回合 ID 校验动态工具调用，Cursor 按每次发送绑定独立回调。Worker 通过单轮私有连接调用 Runner，Runner 在结束或取消时撤销授权。旧版 Codex、无匹配指纹的历史线程和其他仅支持 stdio 的客户端保留原有回收流程。
- 原因是旧 stdio 连接无法证明延迟请求属于哪一轮，导致授权轮换时必须重启整个 Agent。现在仅在客户端能可靠标识调用轮次时复用进程。沙箱就绪检查使用已确认交付的同一聊天连接。重新绑定时复用有效的桥接登录，仍提交本轮签名配置，遇到 401 再重新登录。会话页区分准备回复和等待沙箱。
- 验证使用本地模型、打包后的 Runner 和 Worker、Codex CLI 0.177.4 及 Cursor 的 Node 桥接与 SDK 测试替身。分别连续发送 10 轮，核对进程、原生会话、执行连接和逐轮授权，替换 Worker 后再发送 2 轮。另测跨轮迟到、取消、并发回包、旧客户端回退、确认交付前后的登录与探活次数，以及会话页单测和桌面端 Playwright 用例。
