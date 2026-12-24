# 2026-12-24 由会话队列定义执行记录缺失的语义

- 日期 2026-12-24
- 范围 `plugins/conversation/queue`、`plugins/agent-loop/execution`
- 做了什么　队列返回 `ErrClaimMissing` 并保留原始数据库错误。执行插件按公开错误判断是否需要重新检查空队列。
- 为什么　取消和关闭并发时，工作线程可能已经清理旧任务。能否继续关闭由执行插件判断，具体数据库如何表示记录缺失由队列负责。执行记录缺失本身不能授权接管或清空新任务。
- 如何验证　用 `TestActivationAfterLostCommitResponse` 验证错误链和过期判断，用 `TestCloseDuringTurnRetirement` 验证队列已空、有新任务和执行记录异常缺失三种情况，用 `TestCancelRejectedReplyAllowsRestart` 验证取消、关闭及再次启动。
