# 2026-12-25 Gateway 创建轮询、冷恢复与清理进度

本次修改涉及 `sandbox-gateway/gateway/internal` 下的 api、service、driver、cluster 和 `sandbox-gateway/RUNNER.md`。

## 创建结果未明与主动取消

普通沙箱的 Server 等待逻辑在读到错误时会主动删除实例。Kubernetes 请求发出后丢失结果时，Gateway 保留可轮询的创建状态，允许 GET 或后台巡检持锁复核迟到的 Deployment。明确拒绝仍立即报错。冷恢复在发出请求前持久化独立操作 ID。确认就绪、归属和 Runtime 绑定后，Gateway 在同一次数据库写入中清除释放标记和操作 ID，并记录运行状态。

主动取消未确认的创建时，Gateway 先持久化删除意图，清理部分资源，未观察到对应代次时返回 HTTP 503 和 `delete_pending`。后续巡检继续回收迟到实例。若资源始终没有出现，经过一个配置的就绪确认窗口且再次核实清理完成后才能移除记录。普通轮询不会再次发出创建请求。

## 续租与后台进度

E2B 只对耗尽缩短时限的 GET 提高重试优先级。POST 超时使用的是整个请求剩余时间。孤儿扫描确认一项就交给服务层复查并清理，每次远程查询限定耗时，扫描进度由各副本共享。单机 Gateway 用进程内游标衔接启动扫描和定时删除重试，保留实例在启动成功后遇到数据库回读失败也会进入重查集合。

## 验证

在独立 PostgreSQL 和 Redis 上复现六个故障。用 client-go 模拟延迟提交，覆盖普通创建、主动取消、冷恢复、显式重试和明确拒绝。另以临时 Go 测试将 Server 的 `Manager.launchGuest`、`GatewayClient` 和 Gateway HTTP 路由连接起来，使用模拟的 Runtime 服务端点，分别在第一次和第二次轮询前提交原 Deployment，两种时序均为一次创建、零次删除。

用本地 HTTP 服务模拟 80 个 E2B 实例中前 40 个续租 POST 持续超时，其余 40 个均在 30 秒租期内完成续租。另测慢孤儿查询、跨副本中断续扫及单机删除队列回绕。
