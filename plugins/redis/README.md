# 跨节点通知与临时增量

[Redis](plugin.yaml) 缩短其他节点得知会话有新事件的等待时间。请求、回执和执行租约仍由 [Conversation 队列](../conversation/queue/MODULE.md) 维护。通知可能丢失或重复，读取方始终根据游标回数据库确认进度。

[Register](plugin.go) 读取与 Agent 共用的环境变量 `GRASP_REDIS_URL`，从 `Inputs` 取得上下文和 `identity` 能力。`Outputs.Wakeups` 提供通知接口，`Outputs.Deltas` 提供临时增量读写接口。插件用 `env.OnStop` 登记连接和订阅的清理动作。

## 连接要求

单机和集群启动时都必须通过 `GRASP_REDIS_URL` 连接 Redis。所有构建均由 [Agent](../agent/plugin.go) 打开设备登录连接并检查可用性。所有副本共享同一 Redis 库和凭据密钥。Gateway 单独配置 `SBGW_REDIS_URL`。

`full`、`headless` 还包含本插件，使用同一地址提供队列通知和增量。`development`、`minimal` 的队列通过数据库轮询，设备登录仍使用 Redis。

## 接入与释放

[New](service.go) 根据连接地址中的 Redis 逻辑库编号区分发布订阅通道。注册函数将通知接口以 `queue.wakeups` 的名称提供给 [Conversation](../conversation/plugin.go)。生成器检查 `Signals` 能否赋给消费方的 [Wakeups 接口](../conversation/queue/wake.go)，再把该字段传入队列。`Notify` 发出会话提示，`Watch` 返回通知通道与取消订阅函数。调用方用完要取消订阅，节点退出时由 `Close` 回收后台任务和连接。

## 临时增量

[queue.deltas](deltas.go) 按 Redis 逻辑库、会话和用户消息 ID 划分 Redis 哈希。字段为原 Worker 的 `turnSeq`。每次写入续期 24 小时，按已知键和连续区间读取，无需扫描。这里有临时文本和工具事件，应限制 Redis 访问。通知只携带会话 ID。

[队列](../conversation/queue/deltas.go) 持有执行权时先写增量，再提交 SQL 游标和引用。事务回滚留下的暂存字段不会被读取方当作已确认进度。Redis 故障或缺少前缀时暂停推进。未编入本插件的构建仅在本地保留活动输出。

## 通知接口的使用范围

此插件没有 Vue 页面、浏览器词典或公开 HTTP 路径。浏览器读取的是 [Conversation 的消息与回执](../conversation/openapi/paths/conversation.yaml)。排查跨节点延迟时，先确认队列中的记录和订阅游标，再检查 `queue.wakeups` 的装配与连接状态。

## 边界与评审

检查断线、重复信号和未启用三种情况，读取方应能从持久化游标继续。已读标记、执行权和最终消息由 Conversation 维护。

## 验证

在仓库根目录验证独立通知组件的空实现和无效配置报错。此测试无需运行 Redis 实例。

```bash
go test ./plugins/redis -run '^TestOptionalNotifications$' -count=1
```
