# 2026-12-19（永久删除会话后的迟到写入）

- 2026-12-19，补充 `server/internal/solo/internal/store/project_records_test.go`。[PR #1783 的服务端检查](https://github.com/cocofhu/grasp/actions/runs/50469792718/job/155728007933)中，`solo` 覆盖率为 90.6%，低于 91% 的门槛。
- 在读取会话和提交输入之间，利用引用处理回调完成永久删除。验证迟到的输入和取消会返回记录不存在，准备阶段的错误也不会重新生成对话。另验证重复恢复已结算的回合时仍能识别终态。
- 相关竞态测试连续通过三轮。使用 SQLite、MySQL 8.4 和 PostgreSQL 16 运行服务端全量测试，本地 `solo` 覆盖率为 92.5%，35 个模块均达标，核心包覆盖率为 91.3%。
