# 2026-12-12 工作流历史升级与回滚

- 范围为 `server/internal/database`、`serverschema`、`run`、`share`、`handlers`、`lifecycle`、`models`、`server/modules`、OpenAPI、运行列表、中英文使用文档和 README。
- S12 在数据库启动锁内先取消未结束的旧运行，再按表移除审批、访客和旧节点对话数据。新安装直接使用 41 张业务表的快照。MySQL 的 GORM 删表辅助函数会另取连接，导致已持锁的连接报错。固定表名的 DDL 在原连接执行，支持部分提交后再次启动。
- 运行详情和列表共享会话权限。旧运行的 API 写入被拒绝。删除工作流时只级联删除会话版运行，保留原有的历史记录和产物。旧的 SourceHandle 枚举比较已不存在，一并删除其守卫豁免。
- `TestSchemaSnapshot` 和 `TestUpgradeLegacyWorkflowData` 在 SQLite、MySQL 8.4 和 PostgreSQL 16 上通过。逐表比较仅移除六张表。`TestHistoricalWorkflowRunStaysReadOnly` 验证访问权限和保留历史。隔离环境使用主干和候选代码的数据库启动函数演练 SQLite 升级、再次打开和恢复，校验了库文件、两个文件载荷、节点执行次数及 128000 字节的产物。
- 服务端删除工作流时在运行存储层同时限定待删 ID 和最终删除语句的执行版本，内部完整清理仍能删除所有版本。`TestTokenUsageOutlivesDeletedRunsWorkflowsAndSoloSessions` 原样通过。后端全量测试和 90.5% 的核心覆盖率、前端检查和 35 个浏览器用例通过。
- 同步中英文概念、首次运行、模块、架构和排障说明。清理配置参考和 Unreleased 中已失效的开关，保留已发布版本的历史条目。
- 更新节点应答的 OpenAPI 说明和生成类型。409 沿用统一错误结构，停止声明旧人工审阅的待恢复消息和孤立沙箱操作。保留请求幂等标识、当前回合中断、图片、取点与引用。通过 `npm run check:openapi`。
