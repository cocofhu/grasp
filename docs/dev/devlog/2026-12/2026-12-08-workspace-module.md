# 2026-12-08 Workspace 资料和设置迁移

- 日期 2026-12-08
- 范围 `server/internal/workspace`、`server/internal/workflow/workspaceview`、Workspace 调用方和 HTTP 契约。
- 将工作区资料、调度设置和变量规则下沉到 Workspace。Workflow 提供工作流数量和默认变量。报表沿用原价格配置读写和未知模型显示名。
- 移除 Workspace 对报表的向上依赖。工作流查询归 Workflow，Workspace 和 Setting 由 Workspace 持有。运行时设置仍在原事务提交后按原顺序应用。
- 验证覆盖旧 Gin 录制的 29 份响应、更新审计、调度写入回滚及运行时设置测试。使用双向路由守卫、OpenAPI 客户端检查、三库模式快照和表注册顺序探针。
