# 2026-12-08 模型配置归属 Modelconfig

- 日期：2026-12-08
- 范围：`server/internal/modelconfig`、模型路由调用方、Credential 删除组装、`server/openapi.yaml`、前端生成类型与 lint 配置。
- 做了什么：迁移模型连接和配置的记录、验证与发现入口，移除 `models` 中的路由别名和对应 depguard 例外。登记 19 个已有 HTTP 操作并生成前端类型。
- 为什么：将模型连接与配置的持久化约束集中在所有者。保留凭据删除的原事务，组合入口提供同一事务上的连接清理接口。
- 如何验证：回放改动前录制的 47 份 HTTP 响应和已有 40 份 Visit 响应，核对 SQLite、MySQL、PostgreSQL 模式与 45 项直接注册顺序。执行模型路由、数据库回滚、架构和路由守卫、严格 oasdiff、编码工具生成与服务端和浏览器检查。
