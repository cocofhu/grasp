# 2026-12-11 分离工作流预览抽屉授权

- 日期 2026-12-11
- 范围 `server/internal/{handlers,share,preview,mcp,router}`、服务器装配、预览 OpenAPI、`web/src/lib/inbox` 和 Live 预览浏览器测试。
- 登录用户的运行节点抽屉使用 60 秒一次性票据，在 `/embed-api/drawer/session` 兑换。得到的 30 分钟凭据只能访问该运行节点。重用已有票据和会话表。公开审批和第一方抽屉分别验证存储中的凭据范围。
- 会话执行的工作流沿用 Solo 抽屉。Agent 注册的预览和产物预览绑定运行会话的驻留沙箱，节点切换后仍可打开。抽屉发送的消息进入当前工作流回合，管理员凭据以操作者身份核对并记录运行审计。已有节点抽屉需要从运行页重新打开以获取新票据。
- `TestEmbedSessionFlow` 和 `TestPublicEmbedTicketFlow` 核对两类票据与会话的隔离。`TestChatLiveGenerateThroughAuthenticatedAndEmbedReplies` 在关闭公开审批和 nonce 服务时验证取点标注仍进入 Agent。`TestWorkflowDrawerBindsTheOwnerAndAuditsTheOperator` 验证工作流会话和管理员审计。`TestWorkflowPreviewFollowsTheSessionAcrossNodes` 验证预览跨节点保留。Playwright 的 `signed-in preview pick sends an annotation with public approval routes disabled` 在屏蔽公开审批的情况下从页面选中元素，并提交实际的标注请求。
