# 2026-12-26 Gateway 删除沙箱时原子关闭预留（#1807）

- 日期为 2026-12-26。
- 范围包括 `sandbox-gateway/gateway/internal/{store,service,api}`、`sandbox-gateway/gateway/docs/API.md`、`sandbox-gateway/RUNNER.md` 和 `CHANGELOG.md`。
- Gateway 锁定沙箱行，按受理时保存的 `reservation_key` 取得与创建、显式关闭相同的 PostgreSQL 事务锁，在一次提交中删除行并写入关闭标记。无预留的沙箱只删行。另一副本已删除时重试成功，锁定后未删到行或未能写入标记则回滚。
- 以往副本 B 的重复请求可能在副本 A 删除沙箱后才取得锁，造成第二次分配。删除时保留已用预留的关闭记录，能让迟到请求收到 HTTP 409。新建实例使用新的预留名。
- 在独立 PostgreSQL 16 上用假驱动运行 `TestDelayedDuplicateAfterDestroy`，在取锁前暂停 B，等 A 删除后再放行。修复前创建两次，修复后创建和销毁各一次。`TestFailedDeletionRollsBackClosure` 用检查约束、延迟外键和跳过写入的触发器覆盖双向回滚，验证待删除行仍在、关闭标记不存在且重试成功。未使用真实集群。
