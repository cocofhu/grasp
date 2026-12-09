# 2026-12-08（收件箱与定价 HTTP 契约）

- 日期：2026-12-08
- 范围：`server/internal/inbox/httpapi/`、`server/internal/handlers/`、`server/modules.json`、`server/openapi.yaml`、路由例外清单与 `web/src/lib/api/generated/`
- 做了什么：使用显式的 Inbox 分页与上下文响应类型，登记两个 Inbox 查询和两个 Reporting 定价操作，从规范生成前端类型并删除四条对应的路由例外。
- 为什么：落实 #1473 的模块接口登记，固定分页、定价和收件箱上下文中已使用的字段及省略规则。
- 如何验证：旧 Gin 响应金样覆盖启动、离开收件箱、空页、鉴权、参数错误、价格保存与回读。核对路由和架构守卫、严格 oasdiff、生成校验及 Server、Web、Docs 检查。
