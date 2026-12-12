# 2026-12-12 收紧工作流图的节点与连线

- 日期：2026-12-12
- 范围：`server/internal/{workflowgraph,workflow,engine,handlers,prompts,apperr}` 和网页的工作流编辑器、画布、错误文案及测试。
- 做了什么：在保存、导入、恢复版本、发布和三种启动入口校验节点与连线。允许读取旧图和保存未连完的草稿。面板只提供输入、输出和 Agent，连线只能选成功或回退。会话引擎按连线的回退次数上限执行，省略时仍为 3 次。
- 为什么：草稿和已发布版本可能不同，需要分别校验实际执行的图。保留旧图原始内容供修改，避免静默丢失条件。旧引擎在本步仍需能处理升级前排队的运行，因此相关测试直接写入旧队列记录。
- 如何验证：`TestWorkflowElementsRejectedBeforeWritingOrStarting` 检查两种图版本、三入口、拒绝时零运行记录和修复后发布。`TestSessionDefaultWorkflowRollsBackUsingFreshReviewProducts` 验证修复、复验、通知和回退上限。Playwright 覆盖旧图提示和修复、连线编辑、运行画布及会话页。
