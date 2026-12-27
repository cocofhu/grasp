# 2026-12-27 按当前 Runner 执行限制平台工具授权

## 执行记录

#1863 的 `runner_operation` 指一次执行。在 #1938 的 `1a59030c` 中，`chat_executions` 保存当前轮次、认领标识、租约代次和到期时间，`chat_pending_turns` 的队首检查点保存 Worker 代次。操作号由 `link.TurnOperation` 根据轮次 ID 得到。A1 在同一执行行增加摘要、授权范围和截止时间，移除会话级工具令牌。全新安装无需兼容旧格式。

签发时先确认成员、项目分配、池、实例和 Gateway 当前启动代次，再按队首和执行记录的顺序加锁，复核派发检查点和租约。授权还绑定业务域、用户、会话、Chat、Chat 版本、Agent、Worker、轮次与操作号。只有提交成功才会把原文经私有启动请求交给 Runner。Runner 在转发给 Worker 前移除请求头。Agent 环境、命令行、持久化配置和观察请求均无需平台凭据。

## 有效期与撤销

- 当前持有者通过原租约心跳把仍然有效的授权延长至数据库当前时间之后五分钟。租约过期期间拒绝调用。另一副本接管同一轮次和 Worker 后，在授权有效期内可沿用原授权。心跳不能恢复已过期的授权。
- 工具发现和调用使用签发范围与当前 Agent 授权的交集。写入交互回复和提交工作区交接前再次核对原操作。工具自身的审批、来源检查和受限诊断命名空间保持独立。
- 取消检查点和终态写入在各自事务内撤销授权。原绑定留到队首移除以防再次签发。下一轮即使复用 Worker 也需要新授权。

## 本地复现

将 `TEST_POSTGRES_DSN` 指向允许创建临时数据库的本机测试 PostgreSQL，`TEST_REDIS_ADDR` 指向独立的回环地址 Redis（主机和端口）。测试仅使用合成账户、临时存储和本地进程。

```sh
go test -race -p 1 -count=1 ./plugins/conversation/queue ./plugins/agent-loop/execution/session -run '^Test(Platform.*|SessionBindingLifecycle|PostgresFirstAdmissionSerializesEmptyQueue)$'
go test -race -p 1 -count=1 ./plugins/mcp/host ./plugins/mcp/host/mcptest
go test -p 1 -count=1 ./cmd/grasp -run '^TestPlatformTurnServers$' -v
go test -p 1 -count=1 ./plugins/storage/database -run '^TestSchemaSnapshot$/^postgres$' -v
(cd sandbox-gateway/sandbox && go test -race -p 1 -count=1 ./internal/daemon ./internal/projectchat ./internal/handler -run '^Test(PrivatePlatform.*|TurnBindsOuterOperationBeforeProxy|TurnLostReceiptCountsNativeAndTool)$')
```

双进程用例启动两个独立的 Server 服务实例，共用 PostgreSQL 和 Redis。两个 Chat 同时调用 `get_history`，相互使用凭据时返回 401。用例缩短数据库中的初始截止时间，以真实心跳验证延长，然后停止 A，等待租约过期。B 观察原操作，接续调用并保存回复。完成和下一轮取消后均返回 401。另行检查 SQL、响应、进程日志和配置文件，验证并发签发、回滚、工具收窄、成员与实例变化。

双进程测试以本地替身提供 Gateway、Runner 端事件、仓库和对象存储。另在 Runner 模块使用本地合成 CLI 测试回执丢失。未连接厂商或生产服务。A2 负责本地 stdio 客户端和身份，A3 负责受限路由，A4 负责替换旧产物工具和专用脚本。本项已停止生成旧上传授权文件。
