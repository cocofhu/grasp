# 2026-12-24 网关重装接管、续租与资源池校验

- 范围包括 `sandbox-gateway/gateway`、`sandbox-gateway/RUNNER.md` 和 `docs/motion/src/scenes/Deploy.tsx`。
- 镜像准备成功后才把替换标识和 Runtime 绑定一并写入 PostgreSQL。驱动返回超时后核对工作负载标识。单进程网关也会重试确认写入，避免重复重装。Docker 对两种容器缺失信息采用相同判断。
- E2B 在现有并发上限内预留八个续租名额。按运行实例数分配时间，忽略创建时记录的旧到期时间。同一实例的运行状态最多缓存两秒，日志版本变化即失效。
- 删除和状态核对分别执行，后台单次操作限时二十秒。副本通过 Redis 轮换巡检起点，避免反复卡在同一条记录。
- 数据库首次登记资源池和后端的校验值，保护空库不被配置不同的进程混用。先验证再启动 E2B 维护任务，删除 Kubernetes 工作负载前再核对持久化的命名空间。
- 用隔离的 PostgreSQL 和 Redis、测试 E2B HTTP 服务、Docker 命令测试替身与 client-go 测试客户端复现并验证十一项场景。执行 Gateway 竞态测试、覆盖率检查、静态检查、Server 网关测试和部署演示的 TypeScript 检查。
