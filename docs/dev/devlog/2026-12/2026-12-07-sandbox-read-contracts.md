# 2026-12-07（沙箱读取契约）

- 日期：2026-12-07
- 范围：`sandbox/api`、`sandboxops`、Sandbox 记录查询、HTTP 响应、OpenAPI 和生成的 Web 类型。
- 做了什么：把实时优先的沙箱日志读取归到 SandboxOps，保留 Sandbox 对归档行的读取。列表、详情和容量使用响应 DTO，补齐四个已有 GET operation。
- 为什么：#1472 分开记录读取和 Gateway 编排。#1473 固定现有响应字段与状态码。
- 如何验证：核对列表与详情的现有口令字段、空结果、日志失败和端点可见性。运行 Go、三库模式、路由守卫、oasdiff、Web 类型生成和测试。
