# 2026-12-29 PostgreSQL 在线加表

- 日期为 2026-12-29。
- 范围涵盖 `cmd/grasp`、`plugins/storage/database`、`plugins/agent-loop/execution/session`、`plugins/projects/workspaces` 和 `plugins/sandbox/manager/resident`。
- 为已核准的两条加表路径增加独立命令、可单独移植到旧构建的启动校验，以及新旧节点共存期间的写入限制。默认启动、离线恢复和各数据库快照保持不变。
- 旧进程能继续访问既有表，但在新结构上重启会失败。新共享消息交给旧消费者还可能绕过发送人复核。发布方必须先替换旧节点，再加表，最后分阶段启用新写入。
- 在隔离的 PostgreSQL 16 上验证两个旧版本加表期间的写入、兼容版本重启、重复执行、租户和结构漂移拒绝、锁冲突事务回滚与重试。用业务单测覆盖共享消息、回执重放、标题和项目操作。
