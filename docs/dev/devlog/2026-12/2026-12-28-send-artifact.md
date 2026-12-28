# 2026-12-28 在当前会话发送工作区文件或指定版本

- 日期为 2026-12-28。
- 范围为 `plugins/artifact`、MCP 宿主、Agent 与会话工具清单、`sandbox-gateway/sandbox/internal/projectchat`、`cmd/grasp` 和帮助文档。
- `send_artifact` 接收工作区路径或已登记的 ID 与版本。两者都要求原操作号，使用同一条交付事务。移除独立文件发送入口及其服务端 SFTP 导入链路。
- 为避免登记成功后重试再次上传，Runner 对同号请求排队并等待 HTTP 100 Continue。服务端先检查登记回执，再决定是否读取文件流。交付按会话、轮次和操作号去重，重试保留原版本和说明。后续改动同名文件不会替换消息中的附件。
- 在 SQLite、MySQL 8.4 和 PostgreSQL 16 上运行 `TestSendArtifactResumesAfterRegistrationAndDelivery` 和 `TestSendArtifactConcurrentExisting`。登记后中断交付，更新到 v2 后重试，再丢弃交付响应并重试。5 字节的文件只读取一次，更新到 v3 后历史消息仍引用 v1。16 个同时发送指定版本的请求只产生一条回执和一个附件。Runner 的路径隔离、工具权限、HTTP Range 与队列推送回归通过。
- 让两种输入共用操作标识。路径已登记时，同号请求不能改发另一个版本。指定版本已交付时，同号路径请求在读取文件流前被拒绝。运行隔离网络中的 `TestIsolatedRunnerSendArtifact`，在两次断连后同时重试 8 次，10 个请求合计传输 5 字节。删除本地文件后按 ID 和版本重试，交付仍只有一条。
- 在独立副本中按 minimal 清单物理移除可选插件并重新生成测试表。入口包测试原先在加载时就依赖产物模型，无法进入插件选择检查。改用表名按会话核对两张回执表的行数。裁剪后服务端构建和核心测试通过，完整配置的隔离 Runner 测试仍验证两张表各一行。
