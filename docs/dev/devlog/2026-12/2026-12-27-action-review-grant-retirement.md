# 2026-12-27（在同一事务内结束按轮授权并保留待核对的操作）

- 日期：2026-12-27
- 范围：#1860，`plugins/conversation/queue`、`plugins/agent-loop/execution/session`、`plugins/storage/database/testdata/schema`。
- 原因：外部操作回执和按轮授权共用执行行。结束时必须先清理授权，再根据回执决定能否启动下一条消息。两步中任何一步失败都要保留原执行状态。
- 改动：提取队首领取标识和无活动队首时的核对检查，保留队列锁、事务和原有授权撤销顺序。测试使用相同的会话装配。事务模拟逐项匹配先清理授权三列、再清除或缩减操作状态的 SQL 与参数。
- 数据库审核：保留按轮授权的三列和已移除会话令牌的结构。相对发布分支，三库快照只增加可空的 `action_state` 和非空的 `review_id`。MySQL 的回执列为 longtext，PostgreSQL 为 text。未更改任何键、索引或结构检查规则。
- 验证：在隔离 PostgreSQL 中运行 `TestPlatformActionRetirementPostgres`。在两次更新之后分别注入失败，校验回滚后的原授权、动作回执和队列。重试后，结果齐全时清空状态，结果缺失时仅保留待核对调用和排队顺序。继续或取消均不会恢复旧授权。另核对大回执、跨副本接管和用户选择，使用本机 Redis、测试对象存储和回环业务替身。
