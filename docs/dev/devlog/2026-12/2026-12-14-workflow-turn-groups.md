# 2026-12-14 工作流流转记录与工具刷新

- 日期为 2026-12-14。
- 涉及 `server/internal/{chatsession,engine,handlers,models,prompts,sandboxgw,soloflow}`、`server/cmd/server`、`web/src/{components,lib,locales}` 和 `web/e2e/workflow-solo-pane.spec.ts`。
- 会话对话沿用 Solo。工作流通过可选展示接口按 StateRun 分组，已结束的节点和自动执行过程默认折叠，过往执行可展开。确认与自动指令不作为用户气泡显示。运行详情的投影只读回合归属，历史回合使用已有的稳定投递标识识别控制消息，当前回合优先使用发件箱的类型，保留用户手打的同名文字。
- 旧会话桥在启动时枚举工具。如果缺少代次，确认后可能继续使用不含 node_complete 的工具列表。连接时声明基准，每个工作流回合按执行轮次和完成权限声明工具版本，让只在启动时枚举的客户端更新。自动步骤先查看可选产物清单，避免首轮实现主动索取尚未生成的评审结果。
- 折叠栏复用 ThoughtSummaryStatus。历史节点显示状态和耗时，当前节点突出执行中或正在流转的状态。固定相邻摘要之间的紧凑间距，展开后的正文保留 Solo 排版，浏览器用例同时检查英文、中文和 390 像素宽度。
- 用 TestWorkflowConfirmationRefreshesResidentACPTools、TestWorkflowToolListsReachResidentBridge、TestWorkflowToolsGenerationFollowsVisitAndCompletionPermission、TestWorkflowTranscriptScopesSurviveSettlement 和 TestTranscriptSeparatesVisitsAndGeneratedTurns 验证回合归属、权限和桥接帧。用工作流 Playwright 覆盖确认、流式交接、回滚后第二次实现、展开和刷新。个人 Solo 用例和契约快照保持原样。
