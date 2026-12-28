# 2026-12-28 区分空闲时的即时发送与排队消息操作

- 范围为 `plugins/agent-loop/execution/session/conversation_steer_test.go`。
- [最小配置构建](https://github.com/cocofhu/grasp/actions/runs/52351054393/job/161921397047) 在 `TestConversationSteerByAssignedMessageID` 报错。原用例将即时发送拆成入队和按 ID 修改两步。空闲时消息可能已经执行完，后一步就找不到排队项。
- 运行中保留按服务端消息 ID 操作的断言，检查结果为 `joined`。空闲时走 HTTP 处理器使用的 `SubmitSteer`，等队列清空后复用原请求验证回执。两次都应返回 `next`，且消息只执行一次。
- 对比 `main` 的 `95b7f1f95` 和 PR 的 `c1a51c82b`，该测试、即时发送实现、Go 模块文件和 CI 工作流相同。最小配置下用临时测试代码等候队列清空再执行旧操作，两边各复现 3 次。修正后的用例用单核和四核调度分别重复 20 次。
