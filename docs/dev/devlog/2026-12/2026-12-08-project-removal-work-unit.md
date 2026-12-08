# 2026-12-08（Project 删除工作单元）

- 日期为 2026-12-08。
- 范围包括 `server/internal/project`、`server/internal/workflow`、`server/internal/lifecycle`、组合根的 Project 装配和 `server/modules.json`。
- Lifecycle 在同一个事务中调用 Workflow 清理默认仓库绑定，再调用 Project 删除项目行。Project 服务保留原预读校验，HTTP 入口继续在删除成功后记录审计。
- 按 #1474 第 3 项把跨表用例移到编排层。Project 和 Workflow 通过 `database.Handle` 使用同一个事务并各自写入拥有的表。
- 在 SQLite、MySQL、PostgreSQL 注入最终项目删除失败，核对 Workflow 默认配置回滚及成功后的删除结果。沿用原 HTTP 与审计表征，并核对三库模式快照和表注册次序。
