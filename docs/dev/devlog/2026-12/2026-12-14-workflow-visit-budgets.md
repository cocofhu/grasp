# 2026-12-14 工作流回退、节点时限与折叠导航复审

- 日期：2026-12-14
- 范围：`server/cmd/server`、`server/internal/{chatsession,engine,models,prompts,run,workflow,workflowgraph}`、`web/src/{components,lib/workflow,locales}`、`web/e2e`
- 做了什么：画布模板和手动连线共用失败出口的回退设置，默认最多回退三次。读取旧图时，仅对省略类型的 `fail` 出口补回退语义，显式 `failure` 和条件边仍然拒绝。校验节点 ID，阻止异常运行反复进入同一节点。折叠对话保留全部导航刻度，当前项跟随已展开的提问。
- 为什么：画布保存的图和内置模板原先走了不同的边。执行器用访问起点计算超时还会计入准备时间，澄清又绕过了时限。现在用会话领取回合到持久化终态的区间累计执行时间，回合结算和计时在同一访问事务中生效。没有配置画布时限时沿用平台上限。换节点和重试重置计时，已结算且缺少领取时间的旧回执不补算。复用结果和游标的 JSON 字段，无需迁移。
- 如何验证：Chromium 断言画布保存的拓扑与 `TestSessionCanvasReviewRollback` 执行的图一致，并验证收起末组后长回复滚到底的高亮。用 `TestSessionClarifyBudgetAcrossRestarts`、`TestSessionPlatformBudgetExcludesPreparation`、`TestSessionBudgetFollowsReorderedWorker` 覆盖等待、重启、队列和时限。对保存、发布、启动和存量非法游标分别验证拒绝、零新增运行和只写一次终止记录。
