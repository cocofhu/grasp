# 2026-12-27（核对已发送的外部操作并保留后续队列）

- 日期：2026-12-27
- 范围：#1860，agent-loop 会话执行、conversation 队列和 Web、HTTP、沙箱工具适配及 Worker 观察通道。
- 起因：一轮任务在发送后断线，接回原 Worker 只得到进程失败时，后续任务曾在没有业务回执的情况下启动。
- 改动：按执行事件中的结构化动作和调用号记录已发送操作。普通断线仍先接回原操作，缺少业务结果时在原观察通道按调用号只读查询 Worker 已保留的事件。核对 Chat、Worker 代次、操作号和执行代次，查到的第一份终态结果写入原工具记录。没有回执时仅挂起该对话，展示动作类型、调用号、原因和后续条数。两个入口共用同一决定，继续放行原队列，取消移除这批等待输入。
- 数据库审核：全新安装的 chat_executions 增加 action_state（可空文本）和 review_id（非空字符串，空串表示没有待处理决定）。执行中只记录调用号、类型及已查到的结果。退役时在原队列事务内释放执行槽，清除临时结果，保留缺少回执的动作和尚未启动的有序消息号。决定按租户、会话和原轮次核验，提交后清空两列。沿用主键和队首索引，无新表、定时扫描或迁移脚本。需维护者审核 schema-change。
- 验证：本地隔离 PostgreSQL、Redis、测试 S3、独立连接池和计数 HTTP 服务。运行 TestExternalActionReviewPostgres、TestExternalActionResultsPostgres、TestActionReviewIsolation 的 PostgreSQL 分支及 TestActionReceiptOnOriginalWorker。验证一次 POST、原调用号查询、已知成功或失败、无回执、只读报错、另一个 Chat、重复和相反选择、迟到决定与事务回滚。浏览器验收见 conversation-workspace.spec.ts 的 External action review 两例。
- 边界：不推断任意脚本的外部影响，不从进程退出或空结果推断业务结果。没有通用第三方回执服务。真实邮件、发布、云存储和供应商模型未接入。
