# 2026-12-26（Chat 在用户消息和排队回执一起提交后确认受理）

- 日期：2026-12-26
- 范围：`plugins/agent-loop/execution`、`plugins/conversation`、`plugins/storage`、`plugins/http/handlers` 和 Chat OpenAPI 契约。
- 做了什么：本地和转交给队列持有者的请求都先准备文件内容，在现有队列事务中保存待执行的用户消息、FIFO 条目和回执。普通提交返回 HTTP 202。执行时按实际顺序发布原消息并绑定上下文。撤销或并入活动轮次时移除等待记录，保留回执。恢复使用队首索引、过期租约和按会话读取。
- 为什么：#1846 的复现显示第一轮阻塞时，第二轮虽有队列条目和回执，却没有用户消息。提前发布又会让重排后的消息进入前一轮的历史。持久化和进入历史分开后，接管可沿用原消息号和执行权检查。
- 如何验证：在隔离 PostgreSQL 16 上运行 `go test ./plugins/http/handlers -run '^TestPostgres(WaitingAdmission|AdmissionInterruptions)$' -count=1 -v`。三种中断分别在提交前、提交后回包前和 202 后派发前杀死 HTTP 子进程。接管副本先恢复再重发，重发前执行次数依次为 0、1、1，最终各有一条用户消息和一次执行。另以 SQLite 验证跳过写入的回滚、重排和上下文隔离，以 SQLite、MySQL 和 PostgreSQL 核对索引快照。
