# 2026-12-06（运行状态、节点状态与节点类型改为具名类型）

- 日期：2026-12-06
- 范围：`server/internal/{models,nodereg,engine,services,gateshare,handlers,mcp,tokenledger,enumguard}`、Go 模块依赖、`AGENTS.md`
- 做了什么：集中定义运行状态、节点访问状态、实时节点状态和节点类型，复用终态、活跃状态和合法值判断。运行列表的排序通过 GORM 绑定状态值。新增枚举守卫及其正反例，保留 `entering` 和旧记录里的 `interrupted` 语义。
- 为什么：同名状态散落在多个数据模型和查询中。具名类型让编译器区分运行与节点执行，守卫为新增字面量给出对应常量或参数绑定做法。
- 如何验证：通过 `go build`、`go vet`、`go test ./...`、golangci-lint、配置文档与节点清单校验、运行时测试和 20 轮并发回归。服务端核心覆盖率为 90.8%，枚举守卫单独运行约 1.6 秒。仓库通用门禁和文档构建、审计均通过。
