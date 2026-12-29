# 2026-12-29 项目内按会话回收空闲 Worker

- 日期：2026-12-29
- 范围：`sandbox-gateway/sandbox/`、`plugins/sandbox/gateway/`、中英文沙箱生命周期帮助
- 做了什么：移除项目模式的 Worker 名额和启动预留。每个 Worker 独立检查活动与恢复记录，默认连续空闲 10 分钟后退出。发送前复用或重建同一 Chat 的进程，保留原生会话目录。独立控制台的 Tab 限制保持原样。
- 为什么：旧进程会在回复完成后继续占据项目名额，导致第 9 个 Chat 无法启动。回收需避开新消息、审批、未交付结果和后台子任务。探测失败或无法确认原生历史可以恢复时保留进程。
- 如何验证：在沙箱模块运行 `go test -race ./internal/projectchat ./internal/service ./internal/router`，在根目录运行 `go test ./plugins/sandbox/gateway -run TestProjectChat`。本地使用真实 Codex 和模拟模型接口完成三轮对话，前两轮复用 Worker，空闲回收后第三轮以新进程接回同一原生会话。另用三个内置 MCP 验证控制连接保留和断开两种情况下子进程均退出。
