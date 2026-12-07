# 2026-12-07（产物模块试点）

- 日期：2026-12-07。
- 范围：`server/internal/artifact/`、服务端装配与调用方、模块清单、archguard、OpenAPI 和 Web API 类型。
- 做了什么：以产物 API 分开调用契约与表字段，搬迁应用和 HTTP 处理，接入 SQLite 与 fake 契约测试和 API 宽度守卫。补齐产物 OpenAPI，生成 Web 类型。
- 为什么：让后续模块沿用同样的目录、DTO、装配和验证方式，并保留现有文件与交付语义。
- 如何验证：对照搬迁前后的 HTTP 表征快照和三库模式快照，运行服务端、archguard、前端生成校验和浏览器测试。用 oasdiff 比较发布基线和候选 OpenAPI。
