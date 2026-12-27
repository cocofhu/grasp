# 2026-12-27 按当前 Runner 执行限制平台工具授权

## 执行记录

#1863 的 `runner_operation` 指一次执行。在 #1938 的 `d0d2fd928` 中，`chat_executions` 保存当前轮次、认领标识、租约代次和到期时间，`chat_pending_turns` 的队首检查点保存 Worker 代次。操作号由 `link.TurnOperation` 根据轮次 ID 得到。A1 在同一执行行增加摘要、授权范围和截止时间，移除会话级工具令牌。全新安装无需兼容旧格式。

签发时先确认成员、项目分配、池、实例和 Gateway 当前启动代次，再按队首和执行记录的顺序加锁，复核派发检查点和租约。授权还绑定业务域、用户、会话、Chat、Chat 版本、Agent、Worker、轮次与操作号。只有提交成功才会把原文经私有启动请求交给 Runner。Runner 在转发给 Worker 前移除请求头。Agent 环境、命令行、持久化配置和观察请求均无需平台凭据。

## 有效期与撤销

- 当前持有者通过原租约心跳把仍然有效的授权延长至数据库当前时间之后五分钟。租约过期期间拒绝调用。另一副本接管同一轮次和 Worker 后，在授权有效期内可沿用原授权。心跳不能恢复已过期的授权。
- 工具发现和调用使用签发范围与当前 Agent 授权的交集。写入交互回复和提交工作区交接前再次核对原操作。工具自身的审批、来源检查和受限诊断命名空间保持独立。
- 取消检查点和终态写入在各自事务内撤销授权。原绑定留到队首移除以防再次签发。下一轮即使复用 Worker 也需要新授权。

## 原生工具调用

预审版 `603d0576f` 移除了会话级远端配置，遗漏了原生 CLI 的本地入口。现在有工具授权的 Chat 在配置和 ACP 声明中使用同一个 `grasp-runner mcp --stdio`。保留第三方服务和已有工具审批策略。DeepSeek Harness 的原生 ACP 解析器会忽略缺少 `env` 数组的 stdio 项，因此没有变量时也发送空数组。

绑定时，Server 将获准使用且已安装的工具描述放入签名正文，供 CLI 在首次提示前发现工具。Runner 用 Unix 域套接字对端进程、可执行文件与父进程链核对 Worker 和命令归属。只有该 Worker 能在原操作开始执行时激活授权。首段请求到达时即固定轮次，在途调用与控制器连接分开管理。Runner 只向原操作指定的 Server 地址转发调用，校验响应编号，拒绝重定向和凭据回显。取消、结束、换轮或 Worker 退出会中断旧调用。

## 本地复现

将 `TEST_POSTGRES_DSN` 指向允许创建独立 schema 的本机测试 PostgreSQL，`TEST_REDIS_ADDR` 指向独立的回环地址 Redis（主机和端口）。测试仅使用合成账户、临时存储和本地进程。

```sh
go test -race -p 1 -count=1 ./plugins/conversation/queue ./plugins/agent-loop/execution/session -run '^Test(Platform.*|SessionBindingLifecycle|PostgresFirstAdmissionSerializesEmptyQueue)$'
go test -race -p 1 -count=1 ./plugins/mcp/host ./plugins/mcp/host/mcptest
go test -p 1 -count=1 ./cmd/grasp -run '^Test(CompiledRuntimeBindings|PlatformTurnServers)$' -v
go test -race -p 1 -count=1 ./plugins/agent-loop/execution/session -run '^Test(HandoffRestoresCommittedPromptBeforeWorkerStarts|ArtifactWritesTrackConversationTurns|InvalidArtifactWritesLeaveLastVersionIntact|PeerArtifactStreamsOnceBeforeCompletion|PeerAdmissionRecoversLostAcknowledgement|ConversationSavesTheWholeTimelineOfALongTurn)$'
go test -p 1 -count=1 ./plugins/storage/database -run '^TestSchemaSnapshot$/^postgres$' -v
(cd sandbox-gateway/sandbox && go test -race -p 1 -count=1 ./internal/daemon ./internal/projectchat ./internal/handler -run '^Test(PrivatePlatform.*|TurnBindsOuterOperationBeforeProxy|TurnLostReceiptCountsNativeAndTool)$')
```

双进程用例启动两个独立的 Server 服务实例，共用 PostgreSQL 和 Redis。两个 Chat 同时调用 `get_history`，相互使用凭据时返回 401。用例缩短数据库中的初始截止时间，以真实心跳验证延长，然后停止 A，等待租约过期。B 观察原操作，接续调用并保存回复。完成和下一轮取消后均返回 401。另行检查 SQL、响应、进程日志和配置文件，验证并发签发、回滚、工具收窄、成员与实例变化。

双进程测试以本地替身提供 Gateway、Runner 端事件、仓库和对象存储。另在 Runner 模块使用本地合成 CLI 测试回执丢失。

编译版装配测试与双 Server 共用本地 Runner 替身。测试通过真实队列提交一轮对话，使用启动时收到的短期凭据调用 `tools/list`，按构建选项核对工具和帮助文本。匿名请求和结束后的旧请求都应返回 401。交接恢复测试让模拟退出的发布端沿用相同的工具校验，直接截断本地对象存储中的载荷来模拟损坏。产物测试把权限校验和当前轮次查询交给同一会话服务。

同一提交的竞态检查还暴露了两个问题。丢失回执的测试须在创建会话前注册 GORM 故障回调，以免与队列后台查询同时读写回调表。长轮测试实际提交超过 1.2 万帧。每次写帧时只读取会话号、轮次、执行代次和游标，行锁与租约检查保持不变。测试每 1,024 帧核对持久化进度，包含最后不足一组的帧。每段进度和最后一帧发布后的回复落库各有 30 秒时限，整轮可超过 30 秒。仍对照原始回复核对文本、工具调用和中途追加的指令。

新增的贯穿测试使用正式打包脚本、独立临时目录和本地 MCP Host。在 Linux 安装项目指定的 Node、DeepSeek Harness 和 Python 3 后运行以下命令。可用 `GRASP_RUNTIME_BUNDLE` 指向已构建的本地运行时压缩包。

```sh
go test ./plugins/sandbox/manager ./plugins/sandbox/runtime -run '^Test(PlatformStdioArchives|MCPServersJSONPlatformStdio)$' -count=1
GRASP_PROJECT_E2E=1 go test ./plugins/sandbox/gateway -run '^TestPlatform(StdioRoundTrip|NativeHistory|AgentMatrixHistory)$' -count=1 -v
(cd sandbox-gateway/sandbox && go test -race ./internal/projectchat -count=1)
```

本地普通用户对 `/run` 没有写权限时，Runner 用临时目录下权限为 0700 的独立子目录创建 Unix 套接字。生产环境仍优先使用 `/run`。切换矩阵的 Cursor SDK、Trae 和 Kimi Code 替身沿用实际桥接入口，启动固定的 `grasp-runner mcp --stdio` 命令，完成握手、工具枚举和 `get_history` 调用。模型只接收工具结果。测试检查原生事件、工作区和 Chat 文件中是否出现合成凭据。

两个 Chat 的六份配置都只通过受控命令接入平台工具。Codex 协议替身使用真实命令，覆盖并发、延迟、接管、取消和复用。真实 DeepSeek Harness 通过原生接口调用一次 `get_history`，本地模型替身核实原始用户消息，测试同时要求收到工具完成事件。后者使用正式历史工具实现与合成历史页。未连接厂商或生产服务。#1864 继续覆盖各适配器的生命周期、回收及完整多 Chat 验收。A3 负责受限路由，A4 负责替换旧产物工具和专用脚本。
