# 2026-12-07 工作区变更模块

- 日期：2026-12-07
- 范围：`server/internal/workspacechanges`、Run/Solo 的 owner 查询和行锁、运行时与 HTTP 装配、`server/openapi.yaml`、`web/src/lib/api`
- 做了什么：把四张工作区变更表迁入模块私有存储，发布查询、捕获和事务内删除契约，固定原表名与登记顺序。给现有六个 HTTP 操作补齐 OpenAPI，并复用生成的文件及路径类型。
- 为什么：#1471 第 2 步和 #1473 第 3–5 步。工作区变更通过拥有者的接口读取 Run 配置及获取行锁，Run 和 Solo 继续在原事务内删除归档。
- 如何验证：同一组 17 份 HTTP 快照、SQLite 与内存查询契约、Run/Solo 删除回滚、真实三库模式快照与 owner 锁探针。另运行服务端、前端、架构与 OpenAPI 门禁。
