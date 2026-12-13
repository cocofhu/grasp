# 2026-12-14 工作流投递、确认中断和旧运行清理

- 日期为 2026-12-14。范围包括 `server/internal/{chatsession,soloflow,solo,engine,models,workflowgraph,handlers,prompts,apperr}`、`server/cmd/server`、`web/src`、`web/e2e` 和工作流指南、升级手册。
- 队列按原回合 ID 有界重试领取和派发写入，提交结果不明时先读回执。准备阶段占用工作位，调用 Agent 前才开始计时。回复已落库时用实际保存时间恢复。首次准备失败后只在确认未派发时重用私有指令与变量图片。回合完成或运行结束后清理待投递内容。
- 用户停止会记录具体回合，已提交的结果保持有效。未完成的确认重新等待用户授权。只有手动重试会重置每条回退连线的次数。自动返工和重启保留次数与执行历史。
- 画布和图校验拒绝无法执行的连线组合。草稿可暂缺成功路径，发布和启动时检查从输入可达的非输出节点。运行中丢失路径会失败。历史运行缺少可信的会话所有者，因此只允许管理员在终态逐项删除并留审计，删除工作流仍保留旧历史。
- 复审时注入领取写入失败复现队首丢失，用模拟时钟复现准备 50 秒、执行 20 秒共扣 70 秒。通过 `TestWorkflowClaimFailureKeepsFIFO`、`TestWorkflowBudgetStartsAfterPreparation`、`TestWorkflowRecoveredReplyEndsBudgetAtSave` 和 `TestSessionRetryUsesDispatchEvidence` 核对异常路径。用 `TestSessionInterruptedConfirmation`、`TestSessionExplicitRetryRenewsExhaustedRollbacks`、`TestHistoricalWorkflowRunStaysReadOnly`、`TestStartRunRejectsUnusablePublishedOutlets` 和画布 Chromium 用例核对操作效果。
