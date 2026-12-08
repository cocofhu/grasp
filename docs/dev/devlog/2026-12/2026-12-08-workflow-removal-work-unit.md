# 2026-12-08 Workflow 删除工作单元

- 日期：2026-12-08
- 范围：`server/internal/{workflow,run,artifact,lifecycle}`、服务端装配、模块清单和架构守卫例外名单。
- 做了什么：将 Workflow 删除事务接到 Lifecycle，Run、Artifact、Workflow 的存储通过同一事务上下文执行各自的原查询与删除。HTTP 与 Onboarding 共用生产接线。
- 为什么：让拥有表的模块执行删除，同时维持 #1474 约定的删除范围、顺序和回滚行为。
- 如何验证：在 SQLite、MySQL、PostgreSQL 比对有 Run 与无 Run 的实际 SQL；注入最后一步删除失败，检查每张原表的回滚，并复跑既有 HTTP、Onboarding 和账本保留测试及三库模式快照。
