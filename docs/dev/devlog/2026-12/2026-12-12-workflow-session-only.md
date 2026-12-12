# 2026-12-12 工作流统一由 Solo 会话执行

- 日期为 2026-12-12。
- 范围包括 `server/cmd/server`、`server/internal` 的 engine、runtime、nodereg、soloflow、mcp、share、preview、run 和 HTTP 入口，以及模块清单、OpenAPI、重启用例与 Web 的接口类型。
- S10 删除执行开关、旧调度与沙箱管理、门禁、访客会话、人工审阅与接管、公开分享和页面控制。启动、回复、重试和恢复统一走会话端口。保留自动测试评审的判定产物，复验只认本轮版本。文件投递同时检查运行、节点、回合和执行记录。
- 运行游标和会话收据保存在数据库。引擎只通过纯函数构造提示词，沙箱由会话层管理。架构测试检查整个 engine 包树到 sandboxgw 的直接和间接路径。删除随旧模块失效的清单、覆盖率记录和豁免。
- 删除 visitmodel 的服务、存储和模块，保留 Solo 契约测试引用的配置选择函数，由 soloflow 持有并复用模型配置校验。share 只负责登录抽屉的短期凭据。历史数据表在迁移前保留，Live 历史表不在删除范围内。
- 验证包括 `TestWorkflowSessionSandboxBoundary`、`TestRecoverWorkflowTurnWaitsForItsOwnOperationWithoutResubmitting`、`TestWorkflowFileExportRequiresMatchingResidentAndRunningTurn`、`TestPreUpgradePublicCredentialsCannotAuthorizeADrawer` 和 `TestRestartReattachOnboardingContract`。重启用例分别覆盖零次重试与默认重试的运行中任务和排队任务。
- 交接目标只包含由成功或回退连线直接到达的 Agent，保留不同判定出口并去重。删除旧分支、赋值、审批转发遍历和重启 Compose 的空环境项。历史读取仍能识别旧审批记录。用 TestHandoffTargetsFollowSuccessAndRollback、TestHandoffTargetsKeepDistinctVerdictOutlets 和原有 node_complete 用例验证。
- 公开链接下线后，混合契约测试中仍适用的 Solo 登录预览票据、用户绑定、有效期、跨站拒绝和重复兑换断言由 `TestSoloEmbedHTTPContracts` 继续执行，复用原始快照。清理只属于旧对话、门禁和访客接口的八份孤立样本。工作流抽屉另由 `TestWorkflowDrawerBindsTheOwnerAndAuditsTheOperator` 验证。
- `.github/workflows/ci.yml` 的异步回归继续执行 20 轮竞争检查。旧对话和人工编辑已删除，改为覆盖会话首条引用、重复投递、结果恢复、取消、回退、空闲唤醒和在途回合重连。原有会话崩溃恢复检查保留，九项各通过 20 次。引用发送人通过持久化信封传递，单条引用里的临时用户字段不进 JSON。
- 同步主干 #1709 后复核 `NewVisitEnded` 的两个调用点。它们分别属于已删除的人工审阅和访客模型服务，一并移除仅服务于这两个调用点的构造函数与测试。保留会话队列实际使用的忙碌错误码。
- 合并 #1711 后，移除收件箱缺失节点查询的专用测试，按方法名、文件名和测试名扫描后均无残留引用。分别对 S9 和主干检查增量问题，按新增的 gci 规则调整本链 23 个 Go 文件的导入，逐文件核对导入集合和逻辑不变。将误留在 import 块中的页面控制注释改为说明运行事件的串行写入。
