# 2026-12-08（Solo 住留和模型切换）

- 日期：2026-12-08
- 范围：`server/internal/services`、`server/internal/soloflow`、`server/internal/share`、`server/internal/handlers`、`server/internal/router`、`server/modules.json`、`server/openapi.yaml`、`web/src/lib/api`
- 做了什么：分开 Solo 记录读写和住留编排，共用 Sandbox 仍负责句柄、钩子与锁。Solo 编排负责生命周期和切换工具顺序。保留原双表事务和失败回滚。为七条已有操作登记 OpenAPI，并以同一 DTO 返回会话视图。
- 为什么：完成 #1472 阶段 2，按 #1473 补齐本批旧接口。
- 如何验证：迁移前冻结 15 份真实 Gin 响应，迁移后重放。核对原 CAS、模型设置与回滚、三库模式、服务端和浏览器检查。真实 Agent 和重启重连由 PR 工作流验证。
