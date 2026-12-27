# 2026-12-27 让接管前后的工具回执与提交帧一致

- 日期为 2026-12-27。
- 范围包括 `plugins/conversation/queue`、`plugins/agent-loop/execution/session`、`plugins/sandbox/gateway`、`sandbox-gateway/sandbox/internal/handler` 和 Redis 测试装配。
- 队列在发布前记录外部操作证据，返回实际提交帧。实时回调和恢复读取使用同一份内容。同一位置重试取首份结果，后续位置再收到同一回执时只推进序号。
- 普通观察按已确认位置接收尾段。按调用号单独核对结果时需要查找整个操作，避免漏掉已确认前缀中的回执。
- 在隔离 PostgreSQL 和 Redis 上用本地替身开启竞态检测。两个控制器在第 1、2、4 帧后接管，比较双长回执、重复通知和归档。另验混合调用的两种顺序、队列与授权回收、真实 Runner 跨 Gateway 接续、带序号和无序号的长轮。
