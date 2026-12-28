# 2026-12-25 Gateway 冷恢复重试与迟到资源清理

本次修改涉及 `sandbox-gateway/gateway/internal` 下的 service、driver 和 api，另有 `plugins/sandbox/gateway`、`.github/workflows/ci-gateway.yml` 和 `sandbox-gateway/RUNNER.md`。

## 冷恢复和轮询

已创建但始终未就绪的 Deployment 会挡住下一次冷恢复。确认窗口结束后，用户可以显式重试启动或选择保留数据重装。Gateway 核对归档停机标记、保存的规格、命名空间、操作 ID、Runtime 绑定和 PVC 归属。删除原 Deployment 时附带 UID 与资源版本前置条件，保留 PVC。若原实例在此期间就绪，版本冲突会阻止替换，旧绑定仍可供后续轮询确认。

GET 在同一生命周期锁内分别限制远端探测和数据库回读时间。探测超时后返回持久化的状态。请求取消和回读失败仍向调用方报告。

## 删除和孤儿回收

Kubernetes 创建和重装在 Secret、PVC 或 Deployment 的写入结果不明时保留对应的操作标识。明确取消后，其他副本继续按已派发的资源和操作核对，删除使用核对过的对象版本。重装准备阶段本身不会触发额外等待。具备命名空间内 Secret 列举权限时，巡检还会请求本安装标记的 Secret 元数据。默认角色仍按名称确认已登记资源的删除。

E2B 的普通清单仍省略已消失的虚拟机。孤儿巡检会将明确返回 404 的日志交给清理流程，复查主表、日志版本和服务商标识后回收保留快照。查询失败或归属不符时保留记录。

## 验证

使用独立 PostgreSQL、Redis、client-go 测试客户端和本地 HTTP 服务，覆盖失败的冷恢复、迟到就绪、重装的两种数据策略、前置写入超时、Secret 清单权限和 E2B 恢复后实例消失。慢探测模拟 2.5 秒响应，检查 GET 返回创建中且后台能继续确认。

`ci-gateway` 使用 `gatewaycontract` 构建标签编译 Server 测试客户端，通过真实 HTTP 路由连接 Gateway。测试运行 `Manager.launchGuest` 和 `GatewayClient.WaitRunning`，模拟 Kubernetes 提交与 Runtime 的 session 端点。实例在第一或第二次轮询前就绪时只创建一次，超时取消时验证删除记录最终收回迟到的实例。
