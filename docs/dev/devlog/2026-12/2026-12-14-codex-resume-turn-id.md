# 2026-12-14 恢复 Codex 会话时按启动应答识别回合

- 日期为 2026-12-14。范围是 `sandbox-gateway/sandbox/internal/provider/codex` 的回合生命周期及协议测试。
- 恢复线程时，原生 Codex 会重发上一回合的用量。如果消息在下一次请求发出之后、启动应答之前到达，旧代码会据此绑定上一回合 ID，丢弃当前回合的完成通知。旧的终态也可能被误认成当前结果。
- 仅使用 `turn/start` 应答确定回合 ID。等待应答时继续读取通知，拿到 ID 后按到达顺序处理并过滤其他回合。处理回调时释放锁。没有 ID 时关闭无法追踪的进程，避免会话中仍有未知回合在执行。
- `TestResumeBindsOnlyTheRequestedTurn` 在修复前稳定复现等待超时和错误结算。修复后验证新回合的文本、结束次数、当轮用量和累计用量。`TestUnidentifiedTurnEndsTheAppServer` 验证应答缺少 ID。定向竞态测试通过 10 轮，Codex 包竞态测试通过。
- 在 Docker 中使用原生 Codex CLI 0.177.3 和本地模型夹具，只把恢复时的上一轮用量延迟至下一轮启动。旧运行时在 `restored-fast` 超时，尽管 CLI 已发出本轮的 `turn/completed`。修复后同一场景连续 10 组通过，每组 8 个速度和模型切换场景。保留原探针的超时和断言。
