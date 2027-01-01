# 2027-01-01（项目删除与沙箱启动并发时的清理）

- 日期：2027-01-01
- 范围：`plugins/projects/workspaces/`、`plugins/sandbox/manager/resident/`、`plugins/conversation/records/`、`plugins/agent-loop/execution/session/`、`plugins/http/handlers/`
- 做了什么：首次分配沙箱和重试启动时，在容量事务内锁定项目并核对所有者和生命周期状态。永久删除按项目和所有者选择会话，单独移除工作区仍限定在选中的工作区内。
- 为什么：等待分配的请求可能在项目删除后继续启动。只按工作区记录查找会话，也会遗漏失去工作区关联的历史和消息。
- 如何验证：在项目检查后暂停启动请求，完成删除再放行。检查中断清理时的启动重试和两个数据库连接间的项目锁。移除工作区记录后核对会话计数、消息清理、其他项目历史和私人会话。
