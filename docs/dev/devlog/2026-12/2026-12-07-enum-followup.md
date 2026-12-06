# 2026-12-07（服务端枚举收尾与字段守卫）

- 日期：2026-12-07
- 范围：`server/internal/{models,modelrouting,engine,services,handlers,gateshare,mcp,sandbox,enumguard}`、`server/cmd/server`、`AGENTS.md`
- 做了什么：合并澄清和复审会话的类别，把 5 个模型路由枚举交给 `modelrouting`，并将固定协议字段改为具名字符串。新增 enumguard 规则 7，使用 Go 类型信息识别与枚举比较的普通字符串字段。
- 为什么：让领域内的固定取值由类型表达。对开放的 MCP 名称和凭据工具标识继续沿用原有校验与存储约定。
- 如何验证：全量服务端测试、枚举与错误码守卫、生成物校验通过。用发布分支的 SQLite、MySQL 和 PostgreSQL 快照以及对话与 API JSON 对照验证原有契约。
