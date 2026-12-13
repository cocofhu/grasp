# 2026-12-14 工作流领取和派发后回查失败的恢复

- 日期为 2026-12-14。范围包括 `server/internal/soloflow/session` 和 `server/internal/chatsession`。
- 在领取或派发写入已影响一行、提交应答丢失时，保留该次更新的结果，按同一回合和节点访问核对回执。只有确认仍在原状态时才重写。耗尽次数后，按访问范围和可归属的状态结算未派发回合，释放占用，保留停止标记。
- 故障注入复现了写入已提交、首次回查也失败时的遗漏。原逻辑重复执行条件更新，第二次影响零行，导致队首停在准备中，或准备完成后未调用 Agent 就丢掉首次输入。
- 通过 `TestWorkflowRechecksCommittedReceipt` 覆盖领取和派发两个时点的短暂读失败及连续读失败。通过 `TestWorkflowTurnAbandonmentRespectsReservation` 核对跨访问保护、用户停止、迟到的成功结果和后续消息。连同原有队列和计时回归在 `-race -count=20` 下通过。
