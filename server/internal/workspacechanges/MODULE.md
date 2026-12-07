# 工作区变更

## 职责和契约

本模块属于「产物、预览与工具」，为 Run 和 Solo 捕获 Git 树，保存基线、差异快照和逐文件内容。列表只读取快照元数据，文件接口独立读取归档。HTTP 路由沿用 Run 和 Solo 的会话鉴权，由 `httpapi` 输出 [API DTO](api/changes.go)。

调用方用 `Reader` 查询列表和文件。运行时通过 `Module.Bind` 把当前 Sandbox 绑定为 `Capture`，用于建立基线、开始和结束回合及刷新。API 传递 owner、generation、工作区、节点、迭代和 Git 引用。Sandbox 及归档流由实现层持有。

## 持久化和事务

本模块拥有 `workspace_change_baselines`、`workspace_change_snapshots`、`workspace_change_contents`、`workspace_change_garbages`。表定义位于 `internal/store`，由 `schema.Tables` 在组合根按原顺序注册。

组合根注入 Run 的变更开关查询及 Run、Solo 的 owner 行锁。建立基线先读取开关，再在原事务内锁定 owner 和占用基线。保存基线及发布快照在各自的原事务上锁定同一 owner。列表按 generation 筛选，读取已有快照的文件则按 owner 和快照 ID 授权。归档发布保留最后两份可查询记录，删除归档数据和垃圾入队都在同一事务内完成。

Run 和 Solo 的删除流程在已有事务内绑定 `OwnerDeleter`。它先锁 owner 并读取其归档 ID，随后删除文件内容、快照和基线，最后登记归档回收。Run 删除将在 #1474 的工作单元中继续使用该契约。

## 进程内状态和测试

所有捕获共享并发预算，并按 owner 串行发布。组合根启动归档回收循环，退出时用现有上下文停止它。刷新随请求取消，回合结束以超时受限的独立取消生命周期归档。

在 `server/` 运行 `go test ./internal/workspacechanges/...`。真实 SQLite 和内存实现共用查询契约。模块测试验证两代归档和独立 clone 的基线恢复。HTTP 金样及 Run/Solo 删除回滚测试分别位于 `internal/handlers` 和 `internal/services`。
