# 2026-12-21（恢复 Solo 沙箱接管进度并保护刚恢复的会话）

- 日期为 2026-12-21。
- 涉及 `server/internal/models`、`server/internal/sandbox/internal/store`、`server/internal/sandboxgw`、`server/internal/sandboxops/resident`、`server/internal/solo/internal/store` 和 `server/internal/soloflow`。
- 旧版 Solo 创建记录可能只保存了预留名。清理前按当前部署的网关 ID 和关联标签查找唯一匹配，将真实 ID 与清理意图一起写入。列表查询失败或匹配不唯一时保留记录，删除失败后按已保存的 ID 重试。
- 接管时将真实 ID 与 `adopted` 阶段一起保存。状态写入失败后，周期扫描仍能找到该沙箱，直到运行状态或可重试的错误状态写入成功。
- 在发出启动成功或失败通知前，释放本机和数据库中的启动登记。模拟真实 ID 写入失败且补偿删除也失败，在失败回调中立即重试清理，验证不会因为启动登记尚未释放而误报忙碌。
- 停止后恢复可能复用同一沙箱、重启次数和运行状态。关闭操作校验读取时的活动时间，手动停止在保存沙箱前记录会话版本，确认时重新核对，避免旧操作影响已恢复的会话。
- 使用模拟网关、ACP 和数据库写入故障测试升级清理、删除重试与接管恢复。在 Go 竞态检测下让两个服务实例交错执行停止和恢复，另用 SQLite、MySQL 和 PostgreSQL 的独立连接验证过期写入会被拒绝。
