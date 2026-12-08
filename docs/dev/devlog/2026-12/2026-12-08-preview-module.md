# 2026-12-08 Preview 的登记、反馈与 Live 存储

- 日期：2026-12-08
- 范围：`server/internal/preview`、Run 与 Sandbox 接口、Engine、MCP、HTTP 处理器、数据库注册、OpenAPI 和 Web 客户端
- 做了什么：把预览登记、反馈和 Live 会话持久化集中到 Preview。Run 提供节点能力和工作流名称，Sandbox 提供运行与 Solo 的当前绑定，装配层传入桌面打开函数和语言查询。登记 18 个现有 HTTP 操作并生成 Web 类型。
- 为什么：让 Engine 管理 Live 的锁、队列、补偿和事件顺序，让 Preview 管理查询及存储。保留 Run 删除事务中现有的两张 Preview 表，交由 #1474 的第一个工作单元处理。
- 如何验证：重放 22 条旧 Gin JSON、9 种代理方法、队列满后的补偿和 marker 扫描期间的并发报告。比较三种数据库的模式快照和 45 项注册顺序，执行仓库门禁和严格 oasdiff。
