# Modelconfig 模块

Modelconfig 管理工作区模型连接、模型配置、绑定解析和上游模型发现。`modelrouting` 保留绑定、协议校验、能力和目录的共有数据类型。

- `api` 提供连接、配置及可单独注入的绑定解析和配置读取接口。HTTP 入口和 Engine 从这些接口读取，不访问模型配置表。
- `internal/app` 保留模型组校验、修订号、状态切换、辅助模型检查和上游发现行为。读取目录不写入连接。绑定解析经 Credential 查到选定凭据，完成验证后才解密。
- `internal/store` 持有 `model_connections` 和 `model_configurations`。`schema` 在凭据表之后按原顺序登记这两张表。迁移保留原查询、写入顺序和数据库错误映射。
- 删除 `model_api` 凭据时，组合入口把同一事务传给连接清理端口。Modelconfig 按原 `credential_id` 条件删除连接，Credential 随后删除凭据。#1474 第 4 项继续迁移完整事务。
- `clicatalog.Backend` 是 CLI 目录、凭据和工作流或 Solo 执行记录共用的命名枚举。Modelconfig 的路由 DTO 使用同一枚举。
