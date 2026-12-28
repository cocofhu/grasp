# 2026-12-28 双池路由与双入口隔离验证

- 日期为 2026-12-28，关联 #1882。
- 范围包括 `scripts/v5*`、V3/V4 和启动夹具、`cmd/grasp/v5_live_linux_test.go`、`cmd/grasp/platform_turn_postgres_test.go` 与 [复验指南](../../v5-isolation.md)。
- 将同一安装切换默认池和独立安装共用基础设施分成两个可复现用例。核对真实轮次授权、目标发现、受控新会话交接、缓存与对象归属，逐池切副本后复查。
- 同名账号、项目、文件和相同本地编号可能掩盖误路由。每项交叉拒绝都需要本侧样本，空目录或单独的拒绝响应不能证明隔离。
- 运行 `scripts/test-v5.py`、V3/V4 与启动探针回归，并在隔离的 PostgreSQL、Redis、MinIO 和 Docker 提供方模拟环境验证路由与双入口。用 `TestPlatformTurnEntries` 补充两个同时活跃的真实派发轮次互拒和结束后失效。外部双机记录由操作者提供，已有会话交接留给 #1872 和 #1883。
- 实机复审在 K3s 首次握手前发现限流等待。调整 `sandbox-gateway/gateway/internal/driver/kubernetes`，让同一驱动的 Core、Apps 和 metadata 共用 25 QPS、突发 50 的令牌桶。保留授权、对象和 UID 复查及所有原超时。`TestRunnerClientBudget` 在虚拟时钟下用真实客户端交错读取，检查突发上限、补充速率、命名空间替换拒绝和独立集群互不占用额度。
