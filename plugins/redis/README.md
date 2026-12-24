# 跨节点通知

[Redis](plugin.yaml) 缩短其他节点得知会话有新事件的等待时间。请求、回执和执行租约仍由 [Conversation 队列](../conversation/queue/MODULE.md) 维护。通知可能丢失或重复，读取方始终根据游标回数据库确认进度。

[Register](plugin.go) 读取插件专用的环境变量 `GRASP_REDIS_URL`，从 `Inputs` 取得上下文和 `identity` 能力。`Outputs.Wakeups` 只公开通知接口。插件用 `env.OnStop` 登记连接和订阅的清理动作。

## 哪些部署会连 Redis

| 构建配置 | `GRASP_REDIS_URL` 未设置 | 已设置 |
| --- | --- | --- |
| `full`、`headless` | 跳过 Redis 连接，队列继续轮询 | 按当前安装 ID 建立发布和订阅 |
| `development`、`minimal` | 生成器向队列传入 `nil`，使用轮询 | [Conversation 启动检查](../conversation/service.go) 报错，提示需要包含 Redis 的构建 |

地址只从环境变量读取。排查通知延迟时，先确认构建配置和环境变量，再核对各节点的安装 ID。

## 接入与释放

[New](service.go) 通过 Identity 的 `TenantID()` 确定通道。注册函数将通知接口以 `queue.wakeups` 的名称提供给 [Conversation](../conversation/plugin.go)。生成器检查 `Signals` 能否赋给消费方的 [Wakeups 接口](../conversation/queue/wake.go)，再把该字段传入队列。`Notify` 发出会话提示，`Watch` 返回通知通道与取消订阅函数。调用方用完要取消订阅，节点退出时由 `Close` 回收后台任务和连接。

## 通知接口的使用范围

此插件仅提供进程间的唤醒通知，没有 Vue 页面、浏览器词典或公开 HTTP 路径。浏览器读取的是 [Conversation 的消息与回执](../conversation/openapi/paths/conversation.yaml)。排查跨节点延迟时，先确认队列中的记录和订阅游标，再检查 `queue.wakeups` 的装配与连接状态。

## 边界与评审

只用安装标识划分通道，唤醒只携带会话标识。检查断线、重复信号和未启用三种情况，读取方应能从持久化游标继续。新需求若涉及已读标记或消息正文，应交给 Conversation 的相应模块。

## 验证

在仓库根目录验证未配置地址时的停用行为和无效配置报错。此测试无需运行 Redis 实例。

```bash
go test ./plugins/redis -run '^TestOptionalNotifications$' -count=1
```
