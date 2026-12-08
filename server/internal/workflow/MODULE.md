# Workflow 模块

Workflow 管理工作流的编辑头、版本、发布状态、仓库绑定和 Home 可见性。

- `api` 提供工作流值及 HTTP 目录接口。Engine 的启动入口读取编辑头或已发布版本，返回原读取错误，随后冻结 Run 的图和仓库。
- `internal/app` 负责校验和版本规则。内容变更才追加版本。仅设置变化沿用原保存路径，重复发布和等价恢复保留现有状态。项目绑定交给 Project 的存在性查询，节点类型与 Agent 定义通过原校验和读口提供。
- `internal/store` 持有 WorkflowDef 和 WorkflowVersion。保存、发布、修剪、Agent 改名及删除保持原语句顺序与数据库事务。工作流删除继续清理原事务中的表，版本修剪继续在原查询中检查 Run 的引用。
- Project 删除在原事务中调用 Workflow 清理默认仓库，Engine 的启动事务由 Workflow 写最后运行时间。#1474 把这两条路径接入工作单元。
- `workflowgraph/models` 供编辑头、版本、Run 快照、Workspace 变量与可移植导入共用。导入解码仍产生原类型名称的诊断。
- `schema` 在原第 2、3 项注册两张表。`keyowner` 和 `workspaceview` 分别为 Identity 校验和 Workspace 查询提供原读口。集成测试用 `workflowtest` 写入真实模式。
