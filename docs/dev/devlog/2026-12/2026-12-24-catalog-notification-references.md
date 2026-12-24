# 2026-12-24（区分目录读取失败、会话重启和引用搜索的部分结果）

- 日期为 2026-12-24。
- 范围包括 `plugins/agent/catalog`、`plugins/conversation`、`plugins/reference`、`plugins/storage`、`plugins/http`、`plugins/artifact`、`plugins/mcp`、`plugins/sandbox`、`sandbox-gateway/sandbox/scripts/startup.sh` 和 Web 插件装配。
- Agent 目录读取将快照和文件错误传给 HTTP 层。用两个读取实例验证私有检出中断时，未发布的工作区和配置不会影响旧版本。通知按会话的重启次数、结束时间依次比较已读标记，避免节点时钟偏差吞掉下一次提醒。三库的 `notification_reads` 新增 `restarts`，按本分支全新安装契约生成结构快照。
- 会话引用来源按需创建检索索引，将查询上下文传入候选列表和锚点读取。来源注册时拒绝带类型的空指针。GitHub 搜索额度耗尽时，先过滤有界的混合列表再分页。选择器只缓存成功且完整的第一页，允许重试并遵守服务端的等待时间。
- 将搜索状态和重试逻辑归到引用插件，将产物工具的八条消息归到产物插件。删除模型站点回退和仓库环境变量解码的三处测试专用封装。新的测试直接调用模型 HTTP 接口和沙箱启动脚本。
- 验证使用 `go test ./plugins/agent/catalog/... ./plugins/conversation/notification/... ./plugins/reference/... ./plugins/sandbox/gateway`，配合临时 MySQL、PostgreSQL 和 SQLite 运行 `TestSchemaSnapshot`、`TestNotificationCompletionMarkers`。在 `web` 目录运行 `npm run check:openapi`、`npm run lint` 和 `npm test -- ReferencePicker profile.test.ts`。

## 关闭会话与队列清理

- 在 `plugins/agent-loop/execution` 处理关闭会话时执行记录刚好被清理的情况。只在确认队列为空后接受该结果，随后仍在事务内核对关闭条件和队列快照，保留新任务或执行记录异常的原任务。
- 通过 `go test -race -count=30 -run "TestCloseDuringTurnRetirement|TestCancelRejectedReplyAllowsRestart|TestActivationWithMissingClaimCannotBeTakenOver" ./plugins/agent-loop/execution ./plugins/agent-loop/execution/session` 复验。另在 `plugins/agent/catalog` 验证目录和共享配置的独立恢复，在 `plugins/artifact/internal/delivery` 验证读取执行归属失败后的回滚和重试。
