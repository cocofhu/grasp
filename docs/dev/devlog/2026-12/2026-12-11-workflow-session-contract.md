# 2026-12-11 工作流会话恢复契约

- 日期：2026-12-11
- 范围：`server/cmd/server`、`server/internal/{artifact,chatsession,conversationwire,engine,models,run,sandbox,sandboxops,solo,soloflow}`、模块清单和数据库快照。
- 做了什么：引擎定义会话端口，入口层装配 Solo 会话适配器。按 RunID 幂等打开会话，以稳定请求 ID 入队，按回合 ID 查终态。切换 Agent 前确认上一节点执行里的回合已结束。Agent 写入的当前产物与历史版本都记录来源回合。完成标记来自 MCP 已校验的 `node_complete`，并与对应版本一起存档。
- 为什么：排队请求可能在进入对话记录前被取消，仍需保留幂等依据。新增 `workflow_turns` 保存接收记录、归属和终态，使用唯一活动会话键约束并发投递。产物来源与版本一起落库，同名同内容在不同回合写入也保留各自的来源。新端口将在 S4 按运行执行版本接入调度。
- 如何验证：`TestWorkflowSessionOpensOnceAndRemembersDeliveredRequests`、`TestWorkflowSessionRestoresQueuedInputsAndSettlesClaimedTurns`、`TestWorkflowTurnReceiptsPreserveQueueOrderAndFirstResult`、`TestWorkflowSessionResultQueriesExactArtifactVersions`，以及 SQLite、MySQL、PostgreSQL 的 `TestSchemaSnapshot`。服务端核心覆盖率 90.2%。在 Docker 里用 DeepSeek Flash 跑完现有默认工作流的手动入口，六个节点完成并产出六项产物。

网关启动沙箱后会把预留名称改为实际实例 ID。会话关联未写入时，重新打开按 RunID 和会话 ID 认领已有沙箱。查重和预留复用已有的容量事务，两条独立连接只会预留一条记录。容量已满时，已经拥有沙箱的会话仍可认领它。

`TestWorkflowSessionReattachesResidentAfterLostBinding` 和 `TestWorkflowResidentAdmissionReusesOneReservationAcrossConnections` 覆盖关联丢失、并发打开和满容量时的认领。恢复测试也覆盖暂停后的单次投递、取消暂停队列、从已保存回复恢复失败结果，以及插话被接收和被拒绝时的归属。新增用例通过三轮竞态检测，完整服务端测试和模块覆盖率门槛通过，`soloflow` 为 84.2%。通过实际 S3、S2 构建验证了有数据的 SQLite 升级，既有运行、会话、消息和产物版本均保留。
