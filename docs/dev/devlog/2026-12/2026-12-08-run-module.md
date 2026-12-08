# 2026-12-08（迁移 Run 目录和引用）

- 日期：2026-12-08
- 范围：`server/internal/run`、Run 和 Inbox 调用方、历史读取、数据库注册、守卫与 OpenAPI。
- 做了什么：把 Run 目录、节点访问查询、失败投影和引用移入 Run。Inbox 保留澄清与 Gate 的组装。HTTP 通过独立端口读取和更新访问模型。RunReference 在第 12 项原位注册，内网 Run 的 17 个既有操作登记到 OpenAPI。
- 为什么：让 Run 持有自身查询与引用写入。历史读取仍先核对归属，Run 删除、启动和交付保持原事务与顺序。Codex 认证识别和沙箱环境变量验证继续使用原规则。
- 如何验证：对照 46 条实际 Gin JSON、原 WebSocket 回放、RunReference pin/read、45 项表注册及 SQLite、MySQL、PostgreSQL 模式，跑服务端、根门禁、契约和 Web 检查。
