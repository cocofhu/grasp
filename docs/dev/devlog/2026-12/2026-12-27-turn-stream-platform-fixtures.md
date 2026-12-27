# 2026-12-27 让平台授权测试和长轮测试覆盖流式续传

- 日期为 2026-12-27。
- 范围包括 `cmd/grasp/platform_fixture_test.go` 和 `plugins/agent-loop/execution/session` 的会话测试。
- 平台测试的 Runner 按实际发送顺序给回复和完成事件写入顶层 `turnSeq`，分别为 1 和 2。会话测试统一用 `openConversationFixture` 绑定指定的数据库。
- 长轮测试原先依赖已移除的内存计数器。现在先订阅会话流再放行测试后端，逐帧比对原始 ACP 数据，连同中间的控制帧检查 WebSocket 序号。保留每 1024 帧的进度时限、最终回复的落库时限，以及时间线折叠、文本、用户补充和工具断言。
- 用隔离 PostgreSQL、专用 Redis 和本地替身，在普通用户下开启竞态检测，运行 `TestCompiledRuntimeBindings`、`TestPlatformTurnServers`、`TestConversationSavesTheWholeTimelineOfALongTurn` 和 `TestTurnStreamHandoff`。双 Gateway 用例使用真实 Runner，检查原操作恢复后的分片顺序和各轮调用次数。
