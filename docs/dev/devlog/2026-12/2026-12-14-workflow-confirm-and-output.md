# 2026-12-14 工作流确认重试、文本输出与归档清理

- 日期：2026-12-14
- 范围：`server/internal/{engine,lifecycle,soloflow/session,workflow}`、`web/src/components/{run,canvas}`、`web/src/lib/run/useRunDetail.ts`、中英文文案与 `web/e2e/workflow-solo-pane.spec.ts`。
- 做了什么：成功结算时用当前回合的有效回复补齐缺失的文本输出，保留显式值。删除工作流在同一事务内按运行 ID 清理已归档日志。确认操作在收到新快照后重新判断权限，保留提交保护。已识别来源默认只显示名称，展开可复制，自定义值默认展开。
- 为什么：先前的对话正文可能留在节点记录中，不能当作本回合的输出。已关闭的沙箱没有待回收记录。确认请求的成功回执有时晚于同一节点重新等待，节点 ID 一直不变。
- 如何验证：先在原提交复现空结果卡和插值、删除后残留一条日志，以及两个运行页面在慢响应后均无法重试。修复后通过 `TestSessionTextOutput`、`TestSessionConfirmAgainAfterMissingCompletion` 和工作流删除专项竞态测试，扩展事务用例核对失败回滚与日志清理。工作流 Playwright 7 项通过，来源与详情相关单测 89 项通过。
