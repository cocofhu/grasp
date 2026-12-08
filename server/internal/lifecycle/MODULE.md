# Lifecycle 模块

Lifecycle 编排跨领域的删除与清理用例。工作单元登记在 `server/modules.json`。

- `CredentialRemoval.RemoveCredential` 先由 Credential 读取和校验凭据。遇到 `model_api` 凭据，由 Modelconfig 清理其模型连接，随后由 Credential 删除凭据。两者从上下文取得同一个数据库事务。
- Credential 的调用方在事务成功提交后执行 Codex 清理。
- `ProjectRemoval.RemoveProject` 先由 Workflow 清理默认配置中的仓库引用，再由 Project 删除仓库。两步使用同一个数据库事务。
- `WorkflowRemoval.RemoveWorkflow` 先查询 Run ID，依次删除节点状态、变量、产物主行、门禁、对话和 Run，最后删除 Workflow 版本与头记录。Run、Artifact 和 Workflow 的存储从上下文取得同一个事务。没有 Run 时只执行查询和最后两次删除。
