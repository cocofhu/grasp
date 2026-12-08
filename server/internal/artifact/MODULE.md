# Artifact

上下文：产物、预览与工具。

职责：保存运行和 Solo 产物的现行内容与版本，按作用域打开文件，把指定版本交付给发起的回合。

拥有的表：`Artifact`、`ArtifactVersion`、`ArtifactDelivery`，见 [模块清单](../../modules.json)。本期沿用现有表定义及启库注册。[表注册的暂停记录](https://github.com/cocofhu/grasp/issues/1469#issuecomment-7469411126)

对外接口：[服务接口](api/service.go)、[DTO](api/types.go)、[交付查询](api/delivery_query.go)和[引用查询](api/references.go)。`New` 装配数据库实现，`API()` 提供服务契约，`MCPStore()` 适配现有 MCP 调用。产物 REST 处理函数和共享文件响应在 [httpapi](httpapi/)。

依赖：MCP 原有产物规则，以及预览、运行和工作流的现有交互，见 [模块清单](../../modules.json)。保存文件与交付沿用原事务边界。[跨模块事务 #1474](https://github.com/cocofhu/grasp/issues/1474)

Lifecycle 的 Workflow 删除工作单元调用 `DeleteWorkflowArtifacts`，在同一个事务内按 Run ID 删除产物主行，保留现有版本和交付记录。

不变量：同一个运行中同名产物保留原 ID，版本递增。保存文件先写入负载，再提交引用。交付固定产物版本和发起回合，重复交付保留原记录。

进程内状态：每个服务实例持有组合根设置的文件大小限制。产物、版本和交付记录保存在数据库与文件存储。

测试：在 `server/` 运行 `go test ./internal/artifact/...`。`artifacttest` 对内存 fake 和真实 SQLite 运行同一套契约。
