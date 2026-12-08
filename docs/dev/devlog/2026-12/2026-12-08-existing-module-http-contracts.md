# 2026-12-08（节点队列、运行级 MCP 与页面脚本的 HTTP 契约）

- 日期：2026-12-08
- 范围：`server/internal/chatsession/queue_http.go`、`server/internal/handlers/`、`server/internal/router/route_allowlist.json`、`server/openapi.yaml`、`web/src/lib/api/`
- 做了什么：为节点和审批门禁上游的队列操作、运行级 MCP 传输和两个页面脚本登记八个已有操作，删除对应的路由例外。队列请求和成功响应采用 `chatsession` 的具名 DTO，浏览器调用采用从 OpenAPI 生成的类型。
- 为什么：落实 #1473 第 3–5 步，让已落地模块的 HTTP 契约可以用路由清单和生成器校验。
- 如何验证：在原版 Gin 路由记录响应后运行相同测试，核对队列 JSON、MCP 协议和响应头、页面脚本字节。运行路由守卫、严格 oasdiff、OpenAPI 类型生成校验和变更目录的 CI 对应检查。
