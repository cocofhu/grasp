# 2026-12-27 由 Runner 登记当前聊天的本地文件

- 日期为 2026-12-27。
- 范围为 `sandbox-gateway/sandbox/internal/projectchat`、`plugins/artifact`、`plugins/mcp`、`plugins/http`、会话执行、沙箱归属、队列租约、工具授权和本地诊断。
- `register_artifact` 复用 Worker 启动时绑定的目录和本轮授权，通过受限监听器流式传输原始文件。删除分开的文本、图片和文件登记工具以及脚本安装逻辑。诊断会话仅读取固定探针。
- 为避免响应丢失后的迟到重试覆盖新版本，登记时锁定会话并复核轮次，将 `artifact_registrations` 操作回执与版本一并提交。读取旧版本的存储引用时不展开文件正文。
- 单连接 SQLite 上，复核时另取连接会等待当前事务释放连接。沙箱归属和执行租约查询都沿用登记事务。`TestCurrentTurnUsesRegistrationTransaction` 在 SQLite 和 PostgreSQL 上验证事务内更换所有者或让租约过期会立即使当前轮次的归属复查失败，回滚后原轮次仍然有效。
- 使用独立 PostgreSQL 16 和测试 S3 跑 `TestIsolatedRunnerRegistration`。打包 Runner 经 stdio 登记文本、HTML、Markdown、PNG 和 ZIP，截断上传无可见版本。另用 `TestRegistrationDelayedReplay` 比较两个 HTML 文件名，在 SQLite、MySQL 和 PostgreSQL 上验证 A 的迟到重试返回 v1，B 保持 v2，新操作 C 生成 v3。PostgreSQL 同号并发 16 次只有一条回执。
