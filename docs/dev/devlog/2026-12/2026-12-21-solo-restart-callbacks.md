# 2026-12-21（保护 Solo 重启和再次停止后的快照）

- 日期为 2026-12-21。
- 涉及 `server/internal/solo/`、`server/internal/soloflow/session/` 和 `server/internal/sandboxops/resident/`。
- 恢复、停止和启动回调校验会话当前绑定和重启次数。恢复时推进 `last_active_at`，让旧删除或重启请求能区分同一沙箱上的两次停止。数据库暂时无法记录重启失败时，后台恢复任务和下一次重启请求都会尝试补写。进程重启后仍由启动恢复流程接管。
- 绑定成功后，环境准备和网关创建都可能与关闭并发。现在准备结束会再次核对预留记录。网关创建期间保留待清理记录，等实际沙箱名称落库后再由清理任务释放。
- 使用 `go test -race` 验证旧回调、同一毫秒内再次停止、重启时连续写入失败以及创建前后取消。使用 `TestSchemaSnapshot` 核对 SQLite、MySQL 和 PostgreSQL 的表结构。
