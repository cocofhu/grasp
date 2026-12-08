# 2026-12-08 拆开导入版本和平台凭据的反向依赖

- **日期** 2026-12-08。
- **范围** `server/internal/apperr`、`server/internal/envauth`、`server/internal/services`、`server/cmd/gen-codingtools`、OpenAPI、路由例外与生成的前端类型。
- **做了什么** 让 Workflow 导入与 Agent ZIP 共用版本错误，由编码工具描述生成平台凭据能力。登记已有工作流导入、凭据列表、创建以及两种更新方法。
- **为什么** 解除 Agent 目录对 Workflow 和凭据对模型配置的两条反向引用，让凭据退出阶段 3 的领域环。
- **如何验证** 复用旧 Gin 的 12 份响应表征，对照每个工具的能力，检查五份未触及的生成产物、严格 oasdiff、双向路由守卫、服务端门禁和三库模式快照。
