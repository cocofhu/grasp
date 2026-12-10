# 2026-12-07（Share 模块）

- 日期：2026-12-07
- 范围：server/internal/share、Run 查询、Engine 与 Inbox、HTTP 入口、数据库注册、OpenAPI 与 Web 生成类型。
- 做了什么：私有化六张分享表和分享实现。通过 Share 契约访问普通门禁、评审、预览、嵌入会话和访客对话。复用 Run 所有者的查询和原审计写入顺序，登记 63 个现有 HTTP 操作。
- 为什么：按 #1471 第 3 步建立 Share 的表归属和调用边界，按 #1473 补齐对应的 HTTP 契约。
- 如何验证：先用原实现生成 27 份 HTTP 响应金样，再对比迁移后的金样。检验 SQLite、MySQL 和 PostgreSQL 模式、嵌入会话契约、路由数、OpenAPI 兼容性和生成类型。
