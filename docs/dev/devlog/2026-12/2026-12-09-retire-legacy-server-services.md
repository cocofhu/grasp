# 2026-12-09 退出旧服务包

- 日期：2026-12-09
- 范围：`server/internal/`、`server/cmd/server`、`server/e2e`、`.github/workflows/{ci,fuzz}.yml` 和模块文档
- 做了什么：将 Credential 剩余接线交给领域和 Lifecycle，删除 `internal/services`。按服务归属移动已有测试和夹具，并将服务端竞态及 Agent ZIP 模糊测试指向实际包。
- 为什么：模块已经承担原所有者的生产职责。现有断言、数据库表注册与跨模块事务顺序沿用原约定。
- 如何验证：比对旧包的测试声明、Go 竞态分片和三库模式快照。运行 Server、Docs、根检查及 HTTP、WebSocket、MCP、原生 Agent 和重启场景。
