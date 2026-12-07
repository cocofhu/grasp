# 2026-12-07（Token 账本模块）

- 日期：2026-12-07
- 范围：`server/internal/tokenledger`、`server/internal/database`、`server/internal/serverschema`、`server/internal/run/attribution`、账本读写调用方、OpenAPI 与 `web/src/lib/api`
- 做了什么：账本拥有两张表和 journal 实现，调用方通过 DTO 和读写接口访问。应用与测试共用原顺序的表清单。七个消费接口保持原路由归属并补齐 OpenAPI，前端三个公开类型使用生成定义。
- 为什么：使账本能独立测试，并保持原有记录、回放、报表和 Solo 只读事务的行为。
- 如何验证：七个接口的 24 份 JSON 表征、旧 journal 回放、内存与 SQLite 共用契约、三库数据库模式快照、生成类型校验和 `oasdiff`。
