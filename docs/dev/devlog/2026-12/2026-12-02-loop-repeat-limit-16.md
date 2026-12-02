# 2026-12-02（原地打转判定放宽到连续 16 次相同调用）

- 日期：2026-12-02
- 范围：`sandbox-gateway/sandbox/internal/service/{liveness.go,liveness_test.go}`、`sandbox-gateway/sandbox/docs/PROTOCOL.md`。
- 做了什么：`loopRepeatLimit` 从 8 改为 16，连续 16 次参数完全相同的工具调用才判为原地打转。首次打转仍先带提示续跑一次，再犯才以 `stuck` 结束本轮，这部分不变。协议文档和测试失败提示同步改为 16。
- 为什么：处理 CR 评论时，Agent 连续 8 次相同的 Edit 调用就被判定卡住、回合停止。8 次偏紧，放宽一倍，给 Agent 更多自行纠正的余地。
- 如何验证：`go test ./internal/service/`（sandbox）通过，`TestToolLoop` 和打转续跑用例都引用常量，按 16 次断言。golangci-lint、`go vet ./...`、`cover-check-sandbox.sh 90` 见 PR。
- 未做：已在运行、运行时包尚未更新的沙箱仍按 8 次判定，推送新运行时包后生效。
