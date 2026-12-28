# 2026-12-25 Gateway 在写入预留前校验标签（#1805）

- 日期为 2026-12-25。
- 范围包括 `sandbox-gateway/gateway/internal/{api,service,store}` 和 `CHANGELOG.md`。
- Gateway 在分配资源池前检查原始标签，创建和保存记录时检查写入的标签，关闭预留时检查安装 ID 和预留名。键或值含 NUL 时返回 `ErrInvalidLabel`，创建和关闭接口将其映射为 HTTP 400。
- PostgreSQL 的 `jsonb` 无法表示 NUL。校验解码后的字符串可以保留字面量 `\u0000`，无需改动预留查询或重试逻辑。
- 在 Gateway 模块离线运行 `TestInvalidLabelDoesNotPoisonReservations`、`TestInvalidReservationInputBeforeWrite` 和 `TestValidReservationLabels`。通过内存中的 Gin 上下文验证 400 和驱动未被调用，在未连接数据库的 Store 上验证写入前拒绝无效输入，并检查普通标签及转义文本的编解码。未运行真实服务、数据库集成或跨安装测试。
