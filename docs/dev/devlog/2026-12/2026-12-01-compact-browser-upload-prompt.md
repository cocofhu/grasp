# 2026-12-01（压缩后的网页上传提示）

- 日期：2026-12-01
- 范围：`sandbox-gateway/sandbox/internal/service/bridge_chat.go`、`chat_commands.go`、`bridge_lifecycle_test.go`
- 做了什么：按上传指引、历史节选和本轮用户原文的顺序组装发送给 Agent 的提示，统一写入一次「本轮用户消息」标签。
- 为什么：压缩后的首个 Solo 回合可能同时包含上传指引和对话节选。各段分别加标签时，历史节选会被标成当前用户输入。
- 如何验证：带压缩节选的会话回归测试逐字比较发送给 Agent 的提示，修复前复现重复标签，修复后通过。沙箱 Go 测试、lint、vet、覆盖率门槛和运行时包构建通过。
