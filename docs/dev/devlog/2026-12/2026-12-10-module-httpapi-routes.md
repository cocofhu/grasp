# 2026-12-10（将审计、模型配置、设备登录和报表接口移入模块）

- 日期：2026-12-10
- 范围：`server/internal/{audit,credential,handlers,modelconfig,reporting,router}`、`server/modules/http.json`、`server/e2e/restart_onboarding_test.go`
- 做了什么：把审计、工作区模型连接与配置、GitHub 和 Codex 设备登录、平台状态与 Token 报表的 29 条路由移入各自模块的 `httpapi`。路由器在原有会话组内按原顺序注册。共享 HTTP 层提供审计访问与操作者、分页、管理员检查和错误映射。报表通过调用方获取仍在执行当前节点的等待中工作流数量。将 `internal/handlers` 的行数上限从 14,467 降至 13,743。
- 为什么：完成 #1627 在通知迁移后列出的四批工作，让模块持有本领域的请求解析和响应组装。
- 如何验证：先通过原 Gin 路由记录设备登录及报表读取的快照，再用同一组用例对比迁移后的响应。检查覆盖了会话和跨域请求、错误码、空数组与 `null`、审计附件响应头、WebSocket 和 SSE。路由清单与 OpenAPI 生成声明一致，重启引导契约及架构、文档、枚举和国际化守卫通过。
