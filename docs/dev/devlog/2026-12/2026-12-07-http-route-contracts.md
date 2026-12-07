# 2026-12-07（路由归属与 `/v1` 契约）

- 日期：2026-12-07。
- 范围：`server/modules.json`、`server/internal/archguard/`、`server/internal/router/`、`server/internal/handlers/` 的契约测试、`server/openapi.yaml`、`.github/` 和模块架构指南。
- 做了什么：给 Gin 注册的路由登记模块归属和存量文档白名单，补齐五条 `/v1` 接口的 OpenAPI，接入固定版 oasdiff。
- 为什么：维护模块路由索引，并用实际注册路由、HTTP 快照和规范比较固定接口行为。
- 如何验证：在原实现上运行 `/v1` 快照，再用路由守卫逐条匹配注册项与规范。检查三库模式快照和原测试，执行 PR 策略与 oasdiff 离线测试，并用真实 oasdiff 比对两版规范。
