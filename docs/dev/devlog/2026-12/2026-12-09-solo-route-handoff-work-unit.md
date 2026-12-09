# 2026-12-09（Solo 模型路由交接工作单元）

- 日期：2026-12-09
- 范围：`server/internal/{sandbox,sandboxops/resident,solo,soloflow}`、`server/modules.json`、`server/internal/archguard/allowlist.json`
- 做了什么：在 Soloflow 的事务中先通过 Sandbox 存储写入绑定指纹和端点，再通过 Solo 存储标记当前会话的上下文交接。切换前的独立标记与失败后重接保留原顺序。Solo 存储改用 `database.Handle`，继续沿用原连接及已有的语句上下文。
- 为什么：完成 #1474 第 6 项。两个模块各自访问其拥有的表，路由和会话标记仍按原顺序一起提交或回滚。
- 如何验证：SQLite、MySQL 和 PostgreSQL 上比对了 21 条真实 SQL 及参数。注入最后一次 Solo 写入失败，确认 Sandbox 端点、绑定和时间戳回滚，独立标记保留。Sandbox、Solo、Soloflow、三库模式快照、表注册次序、嵌套事务和架构守卫检查通过。
