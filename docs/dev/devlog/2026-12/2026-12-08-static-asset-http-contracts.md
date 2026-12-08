# 2026-12-08（静态资源的 HTTP 契约）

- 日期：2026-12-08
- 范围：`server/internal/router/`、`server/openapi.yaml`、`web/src/lib/api/generated/`
- 做了什么：登记 assets、fonts 与 favicon 的六个既有 GET/HEAD 操作，运行前端类型生成并删除对应路由例外。
- 为什么：落实 #1473 第 3–4 步，让静态文件的媒体类型、字节范围、条件请求和缺失资源响应通过路由守卫和契约校验。
- 如何验证：通过原版 Gin 路由固定 68 项响应，核对 34 组 GET/HEAD、文件字节、缓存验证与响应头。运行严格 oasdiff、路由守卫、前端生成校验和变更目录的 CI 对应检查。
