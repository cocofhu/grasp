# 2026-12-08（迁移 Workflow 目录与版本）

- 日期：2026-12-08
- 范围：`server/internal/workflow`、`server/internal/workflowgraph/models`、Workflow 调用方、服务端注册、守卫清单和 OpenAPI。
- 做了什么：让 Workflow 持有编辑头和版本记录。Engine 注入工作流读取和原事务内的更新时间接口。Project 在原删除事务内调用 Workflow 清理默认仓库。为 13 个已上线的 Workflow 操作登记 OpenAPI。
- 为什么：让 Workflow 处理其自身状态、校验和持久化，让编排方通过原语义的接口完成跨模块读取和写入。
- 如何验证：回放原有 Workflow、版本、导入、API Key 以及新增的写入、目录和删除回滚金样。对照数据库注册顺序与三库模式，跑服务端、根门禁、契约与 Web 验证。
